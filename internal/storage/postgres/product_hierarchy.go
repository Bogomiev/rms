package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"rms/internal/domain/models"
	"rms/internal/storage"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

const hierarchyColumns = "id, code, name, parent_id, level, marked"

// Missing parents serve as roots until their records arrive from 1C.
const hierarchyRoots = `NOT EXISTS (SELECT 1 FROM product_hierarchy p WHERE p.id = h.parent_id)`

func (s *Storage) ProductHierarchy(ctx context.Context, parentID *uuid.UUID) ([]models.ProductHierarchy, error) {
	query := `WITH RECURSIVE tree AS (
  SELECT h.* FROM product_hierarchy h WHERE ` + hierarchyRoots + `
  UNION ALL
  SELECT h.* FROM product_hierarchy h JOIN tree t ON h.parent_id = t.id
 ) SEARCH DEPTH FIRST BY name, id SET path
 SELECT ` + hierarchyColumns + ` FROM tree ORDER BY path`
	var args []any
	if parentID != nil {
		query = "SELECT " + hierarchyColumns + " FROM product_hierarchy WHERE parent_id = $1 ORDER BY name, id"
		args = append(args, *parentID)
	}
	return s.queryProductHierarchy(ctx, query, args...)
}

func (s *Storage) SearchProductHierarchy(ctx context.Context, id *uuid.UUID) ([]models.ProductHierarchy, error) {
	if id == nil {
		return s.ProductHierarchy(ctx, nil)
	}
	return s.queryProductHierarchy(ctx, "SELECT "+hierarchyColumns+" FROM product_hierarchy WHERE id = $1", *id)
}

func (s *Storage) queryProductHierarchy(ctx context.Context, query string, args ...any) ([]models.ProductHierarchy, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := []models.ProductHierarchy{}
	for rows.Next() {
		var group models.ProductHierarchy
		if err := rows.Scan(&group.ID, &group.Code, &group.Name, &group.ParentID, &group.Level, &group.Marked); err != nil {
			return nil, err
		}
		groups = append(groups, group)
	}
	return groups, rows.Err()
}

const hierarchyRecords = `jsonb_to_recordset($1::jsonb)
 AS g(id uuid, code text, name text, parent_id uuid, level integer, marked bool)`

const insertHierarchy = `INSERT INTO product_hierarchy (id, code, name, parent_id, level, marked)
 SELECT g.id, g.code, g.name, g.parent_id, g.level, g.marked FROM ` + hierarchyRecords

func (s *Storage) SaveGoods(ctx context.Context, goods models.Goods) error {
	return s.changeHierarchy(ctx, func(tx *sql.Tx) error {
		if len(goods.Hierarchy) > 0 {
			data, err := json.Marshal(hierarchyNames(goods.Hierarchy))
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, insertHierarchy+` ON CONFLICT (id) DO UPDATE SET
     code = EXCLUDED.code, name = EXCLUDED.name, parent_id = EXCLUDED.parent_id, level = EXCLUDED.level, marked = EXCLUDED.marked`, string(data)); err != nil {
				return err
			}
		}
		return upsertProductBatches(ctx, tx, goods.Items)
	})
}

// hierarchyNames is the groups with the names without the marks of 1C (models.ProductName).
func hierarchyNames(groups []models.ProductHierarchy) []models.ProductHierarchy {
	out := make([]models.ProductHierarchy, len(groups))
	for i, g := range groups {
		g.Name = models.ProductName(g.Name)
		out[i] = g
	}
	return out
}

func (s *Storage) AddProductHierarchy(ctx context.Context, groups []models.ProductHierarchy) error {
	return s.writeHierarchy(ctx, groups, insertHierarchy)
}

func (s *Storage) UpdateProductHierarchy(ctx context.Context, groups []models.ProductHierarchy) error {
	return s.writeHierarchy(ctx, groups, `UPDATE product_hierarchy h
 SET code = g.code, name = g.name, parent_id = g.parent_id, level = g.level, marked = g.marked
 FROM `+hierarchyRecords+` WHERE h.id = g.id`)
}

func (s *Storage) writeHierarchy(ctx context.Context, groups []models.ProductHierarchy, query string) error {
	if len(groups) == 0 {
		return nil
	}
	data, err := json.Marshal(hierarchyNames(groups))
	if err != nil {
		return err
	}
	return s.changeHierarchy(ctx, func(tx *sql.Tx) error {
		return execHierarchyChange(ctx, tx, len(groups), query, string(data))
	})
}

func (s *Storage) DeleteProductHierarchy(ctx context.Context, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	values := make([]string, len(ids))
	for i, id := range ids {
		values[i] = id.String()
	}
	return s.changeHierarchy(ctx, func(tx *sql.Tx) error {
		return execHierarchyChange(ctx, tx, len(ids), "DELETE FROM product_hierarchy WHERE id = ANY($1::uuid[])", pq.Array(values))
	})
}

func execHierarchyChange(ctx context.Context, tx *sql.Tx, expected int, query string, arg any) error {
	result, err := tx.ExecContext(ctx, query, arg)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != int64(expected) {
		return storage.ErrNotFound
	}
	return nil
}

func (s *Storage) changeHierarchy(ctx context.Context, change func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize parent changes so concurrent writes cannot introduce a cycle.
	if _, err := tx.ExecContext(ctx, "LOCK TABLE product_hierarchy IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}
	if err := change(tx); err != nil {
		return err
	}
	if err := markInactiveProducts(ctx, tx); err != nil {
		return err
	}
	var acyclic bool
	err = tx.QueryRowContext(ctx, `WITH RECURSIVE tree(id) AS (
  SELECT h.id FROM product_hierarchy h WHERE `+hierarchyRoots+`
  UNION ALL
  SELECT h.id FROM product_hierarchy h JOIN tree t ON h.parent_id = t.id
 )
 SELECT (SELECT count(*) FROM tree) = (SELECT count(*) FROM product_hierarchy)`).Scan(&acyclic)
	if err != nil {
		return err
	}
	if !acyclic {
		return fmt.Errorf("product hierarchy contains a parent cycle")
	}
	return tx.Commit()
}
