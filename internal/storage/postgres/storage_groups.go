package postgres

import (
	"context"
	"database/sql"

	"rms/internal/storage"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"rms/internal/domain/models"
)

// activeProducts lists the products of the active assortment: stock above zero in at least one store.
const activeProducts = `SELECT DISTINCT product_id FROM stocks WHERE stock>0`

// productGroups gives the storage group of every product (pg): its own one, set by hand (own; NULL — none), or else
// the group of the product hierarchy — of the nearest node above the product with one (hierarchy_group_id). hg is
// every node of the hierarchy with that group; a node whose parent is not in the hierarchy is a root.
const productGroups = `WITH RECURSIVE hg(id,storage_group_id) AS (
 SELECT h.id,d.storage_group_id FROM product_hierarchy h LEFT JOIN hierarchy_storage_groups d ON d.hierarchy_id=h.id
  WHERE NOT EXISTS(SELECT 1 FROM product_hierarchy p WHERE p.id=h.parent_id)
 UNION ALL
 SELECT h.id,COALESCE(d.storage_group_id,hg.storage_group_id) FROM product_hierarchy h JOIN hg ON h.parent_id=hg.id
  LEFT JOIN hierarchy_storage_groups d ON d.hierarchy_id=h.id),
 pg AS (SELECT p.id product_id,CASE WHEN s.product_id IS NULL THEN hg.storage_group_id ELSE s.storage_group_id END storage_group_id,
  s.product_id IS NOT NULL own,hg.storage_group_id hierarchy_group_id,hg.id hierarchy_id
  FROM products p LEFT JOIN product_storage_groups s ON s.product_id=p.id LEFT JOIN hg ON hg.id=p.parent_id)
`

func (s *Storage) StorageGroups(ctx context.Context) ([]models.StorageGroup, error) {
	// The products of a group: those it is the storage group of, by hand or by the hierarchy.
	rows, err := s.db.QueryContext(ctx, productGroups+`SELECT g.id,g.name,g.note,g.icon,g.temp_min::float8,g.temp_max::float8,g.default_type_id,count(p.product_id),count(a.product_id),
 (SELECT COALESCE(array_agg(l.type_id ORDER BY l.type_id),'{}') FROM equipment_type_groups l WHERE l.group_id=g.id)
 FROM storage_groups g LEFT JOIN pg p ON p.storage_group_id=g.id
 LEFT JOIN (`+activeProducts+`) a ON a.product_id=p.product_id
 GROUP BY g.id ORDER BY g.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.StorageGroup{}
	for rows.Next() {
		var v models.StorageGroup
		var types pq.Int64Array
		if err = rows.Scan(&v.ID, &v.Name, &v.Note, &v.Icon, &v.TempMin, &v.TempMax, &v.DefaultTypeID, &v.Products, &v.Active, &types); err != nil {
			return nil, err
		}
		v.TypeIDs = []int64(types)
		out = append(out, v)
	}
	return out, rows.Err()
}
// tradeTypes checks that the types given to a group (its allowed types and its default) are trade equipment: an
// unknown type or a type of another kind is invalid. The temperature mode of a type does not matter: the page marks
// a type that does not suit the conditions of the group.
func tradeTypes(ctx context.Context, tx *sql.Tx, in models.StorageGroupInput) error {
	ids := []int64{}
	if in.TypeIDs != nil {
		ids = append(ids, *in.TypeIDs...)
	}
	if in.DefaultTypeID != nil {
		ids = append(ids, *in.DefaultTypeID)
	}
	var bad bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM unnest($1::smallint[]) v(id) LEFT JOIN equipment_types t ON t.id=v.id WHERE t.id IS NULL OR t.kind<>'trade')", pq.Array(ids)).Scan(&bad)
	if err == nil && bad {
		err = storage.ErrInvalid
	}
	return err
}

// setGroupTypes keeps the allowed types of a group: the given ones (nil — as they are) and the default type.
func setGroupTypes(ctx context.Context, tx *sql.Tx, id int64, in models.StorageGroupInput) error {
	if in.TypeIDs != nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM equipment_type_groups WHERE group_id=$1 AND NOT type_id=ANY($2::smallint[])", id, pq.Array(*in.TypeIDs)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO equipment_type_groups(group_id,type_id) SELECT $1,unnest($2::smallint[]) ON CONFLICT DO NOTHING", id, pq.Array(*in.TypeIDs)); err != nil {
			return personnelError(err)
		}
	}
	if in.DefaultTypeID != nil {
		if _, err := tx.ExecContext(ctx, "INSERT INTO equipment_type_groups(group_id,type_id) VALUES($1,$2) ON CONFLICT DO NOTHING", id, *in.DefaultTypeID); err != nil {
			return personnelError(err)
		}
	}
	return nil
}

// AddStorageGroup adds a group with its allowed equipment types (trade equipment only).
func (s *Storage) AddStorageGroup(ctx context.Context, in models.StorageGroupInput) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err = tradeTypes(ctx, tx, in); err != nil {
		return 0, err
	}
	var id int64
	if err = tx.QueryRowContext(ctx, "INSERT INTO storage_groups(name,note,icon,temp_min,temp_max,default_type_id) VALUES($1,$2,$3,$4,$5,$6) RETURNING id",
		in.Name, in.Note, in.Icon, in.TempMin, in.TempMax, in.DefaultTypeID).Scan(&id); err != nil {
		return 0, personnelError(err)
	}
	if err = setGroupTypes(ctx, tx, id, in); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// SaveStorageGroup saves a group and its allowed equipment types (trade equipment only).
func (s *Storage) SaveStorageGroup(ctx context.Context, id int64, in models.StorageGroupInput) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = tradeTypes(ctx, tx, in); err != nil {
		return err
	}
	if err = affected(tx.ExecContext(ctx, "UPDATE storage_groups SET name=$2,note=$3,icon=$4,temp_min=$5,temp_max=$6,default_type_id=$7 WHERE id=$1",
		id, in.Name, in.Note, in.Icon, in.TempMin, in.TempMax, in.DefaultTypeID)); err != nil {
		return err
	}
	if err = setGroupTypes(ctx, tx, id, in); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteStorageGroup leaves the products of the group without a group.
func (s *Storage) DeleteStorageGroup(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM storage_groups WHERE id=$1", id))
}

// StorageGroupProducts lists all catalog products with their storage groups (own or by the hierarchy), by name.
func (s *Storage) StorageGroupProducts(ctx context.Context) ([]models.StorageGroupProduct, error) {
	rows, err := s.db.QueryContext(ctx, productGroups+`SELECT p.id,p.code,p.name,p.is_thermal_mode,a.product_id IS NOT NULL,g.storage_group_id,
 g.own,g.hierarchy_group_id,g.hierarchy_id
 FROM products p JOIN pg g ON g.product_id=p.id
 LEFT JOIN (`+activeProducts+`) a ON a.product_id=p.id
 ORDER BY p.name,p.code,p.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.StorageGroupProduct{}
	for rows.Next() {
		var v models.StorageGroupProduct
		var group, hierarchyGroup sql.NullInt64
		var node uuid.NullUUID
		if err = rows.Scan(&v.ID, &v.Code, &v.Name, &v.ThermalMode, &v.Active, &group, &v.Own, &hierarchyGroup, &node); err != nil {
			return nil, err
		}
		if group.Valid {
			v.StorageGroupID = &group.Int64
		}
		if hierarchyGroup.Valid {
			v.HierarchyGroupID = &hierarchyGroup.Int64
		}
		if node.Valid {
			v.HierarchyID = &node.UUID
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SetProductsStorageGroup sets the storage group of the products by hand in one statement (all or nothing): a group,
// or none (no group whatever the hierarchy gives); a nil group without none gives them the group of the hierarchy.
// An unknown product or group is a conflict.
func (s *Storage) SetProductsStorageGroup(ctx context.Context, products []uuid.UUID, group *int64, none bool) error {
	ids := make([]string, len(products))
	for i, id := range products {
		ids[i] = id.String()
	}
	if group == nil && !none {
		_, err := s.db.ExecContext(ctx, "DELETE FROM product_storage_groups WHERE product_id=ANY($1::uuid[])", pq.Array(ids))
		return personnelError(err)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO product_storage_groups(product_id,storage_group_id)
 SELECT DISTINCT unnest($1::uuid[]),$2::smallint
 ON CONFLICT (product_id) DO UPDATE SET storage_group_id=EXCLUDED.storage_group_id
 WHERE product_storage_groups.storage_group_id IS DISTINCT FROM EXCLUDED.storage_group_id`, pq.Array(ids), group)
	return personnelError(err)
}

// StorageHierarchy lists the product hierarchy of 1C in the order of the tree (depth first, by name) with the storage
// group of every node.
func (s *Storage) StorageHierarchy(ctx context.Context) ([]models.StorageHierarchyNode, error) {
	rows, err := s.db.QueryContext(ctx, `WITH RECURSIVE tree AS (
  SELECT h.*,false child FROM product_hierarchy h WHERE NOT EXISTS(SELECT 1 FROM product_hierarchy p WHERE p.id=h.parent_id)
  UNION ALL
  SELECT h.*,true FROM product_hierarchy h JOIN tree t ON h.parent_id=t.id
 ) SEARCH DEPTH FIRST BY name,id SET path
 SELECT t.id,CASE WHEN t.child THEN t.parent_id END,t.code,t.name,t.level,t.marked,d.storage_group_id
 FROM tree t LEFT JOIN hierarchy_storage_groups d ON d.hierarchy_id=t.id ORDER BY t.path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.StorageHierarchyNode{}
	for rows.Next() {
		var v models.StorageHierarchyNode
		var parent uuid.NullUUID
		var group sql.NullInt64
		if err = rows.Scan(&v.ID, &parent, &v.Code, &v.Name, &v.Level, &v.Marked, &group); err != nil {
			return nil, err
		}
		if parent.Valid {
			v.ParentID = &parent.UUID
		}
		if group.Valid {
			v.StorageGroupID = &group.Int64
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SetHierarchyStorageGroup sets the storage group of the nodes of the hierarchy in one statement (all or nothing); a
// nil group gives them the group of the node above. An unknown node or group is a conflict.
func (s *Storage) SetHierarchyStorageGroup(ctx context.Context, nodes []uuid.UUID, group *int64) error {
	ids := make([]string, len(nodes))
	for i, id := range nodes {
		ids[i] = id.String()
	}
	if group == nil {
		_, err := s.db.ExecContext(ctx, "DELETE FROM hierarchy_storage_groups WHERE hierarchy_id=ANY($1::uuid[])", pq.Array(ids))
		return personnelError(err)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO hierarchy_storage_groups(hierarchy_id,storage_group_id)
 SELECT DISTINCT unnest($1::uuid[]),$2::smallint
 ON CONFLICT (hierarchy_id) DO UPDATE SET storage_group_id=EXCLUDED.storage_group_id
 WHERE hierarchy_storage_groups.storage_group_id<>EXCLUDED.storage_group_id`, pq.Array(ids), *group)
	return personnelError(err)
}
