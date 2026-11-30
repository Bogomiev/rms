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

func (s *Storage) StorageGroups(ctx context.Context) ([]models.StorageGroup, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT g.id,g.name,g.note,g.icon,g.temp_min::float8,g.temp_max::float8,g.default_type_id,count(p.product_id),count(a.product_id)
 FROM storage_groups g LEFT JOIN product_storage_groups p ON p.storage_group_id=g.id
 LEFT JOIN (`+activeProducts+`) a ON a.product_id=p.product_id
 GROUP BY g.id ORDER BY g.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.StorageGroup{}
	for rows.Next() {
		var v models.StorageGroup
		if err = rows.Scan(&v.ID, &v.Name, &v.Note, &v.Icon, &v.TempMin, &v.TempMax, &v.DefaultTypeID, &v.Products, &v.Active); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
// typeSuits is the condition of a type t suiting the conditions $1…$2 of a group: a group without cooling
// takes a type without a temperature mode, otherwise the allowed range of the type lies within the group's.
const typeSuits = `CASE WHEN $1::numeric IS NULL THEN t.class='none' ELSE t.class<>'none' AND t.temp_lo>=$1 AND t.temp_hi<=$2 END`

// defaultTypeSuits checks the default type of a group; an unknown or unsuitable type is invalid.
func (s *Storage) defaultTypeSuits(ctx context.Context, in models.StorageGroupInput) error {
	if in.DefaultTypeID == nil {
		return nil
	}
	var ok bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM equipment_types t WHERE t.id=$3 AND "+typeSuits+")", in.TempMin, in.TempMax, *in.DefaultTypeID).Scan(&ok)
	if err == nil && !ok {
		err = storage.ErrInvalid
	}
	return err
}
func (s *Storage) AddStorageGroup(ctx context.Context, in models.StorageGroupInput) (int64, error) {
	if err := s.defaultTypeSuits(ctx, in); err != nil {
		return 0, err
	}
	var id int64
	err := s.db.QueryRowContext(ctx, "INSERT INTO storage_groups(name,note,icon,temp_min,temp_max,default_type_id) VALUES($1,$2,$3,$4,$5,$6) RETURNING id",
		in.Name, in.Note, in.Icon, in.TempMin, in.TempMax, in.DefaultTypeID).Scan(&id)
	return id, personnelError(err)
}
func (s *Storage) SaveStorageGroup(ctx context.Context, id int64, in models.StorageGroupInput) error {
	if err := s.defaultTypeSuits(ctx, in); err != nil {
		return err
	}
	return affected(s.db.ExecContext(ctx, "UPDATE storage_groups SET name=$2,note=$3,icon=$4,temp_min=$5,temp_max=$6,default_type_id=$7 WHERE id=$1",
		id, in.Name, in.Note, in.Icon, in.TempMin, in.TempMax, in.DefaultTypeID))
}

// DeleteStorageGroup leaves the products of the group without a group.
func (s *Storage) DeleteStorageGroup(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM storage_groups WHERE id=$1", id))
}

// StorageGroupProducts lists all catalog products with their storage groups, by name.
func (s *Storage) StorageGroupProducts(ctx context.Context) ([]models.StorageGroupProduct, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.id,p.code,p.name,p.is_thermal_mode,a.product_id IS NOT NULL,g.storage_group_id
 FROM products p LEFT JOIN product_storage_groups g ON g.product_id=p.id
 LEFT JOIN (`+activeProducts+`) a ON a.product_id=p.id
 ORDER BY p.name,p.code,p.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.StorageGroupProduct{}
	for rows.Next() {
		var v models.StorageGroupProduct
		var group sql.NullInt64
		if err = rows.Scan(&v.ID, &v.Code, &v.Name, &v.ThermalMode, &v.Active, &group); err != nil {
			return nil, err
		}
		if group.Valid {
			v.StorageGroupID = &group.Int64
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SetProductsStorageGroup sets the storage group of the products in one statement (all or nothing);
// a nil group clears it. An unknown product or group is a conflict.
func (s *Storage) SetProductsStorageGroup(ctx context.Context, products []uuid.UUID, group *int64) error {
	ids := make([]string, len(products))
	for i, id := range products {
		ids[i] = id.String()
	}
	if group == nil {
		_, err := s.db.ExecContext(ctx, "DELETE FROM product_storage_groups WHERE product_id=ANY($1::uuid[])", pq.Array(ids))
		return personnelError(err)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO product_storage_groups(product_id,storage_group_id)
 SELECT DISTINCT unnest($1::uuid[]),$2::smallint
 ON CONFLICT (product_id) DO UPDATE SET storage_group_id=EXCLUDED.storage_group_id
 WHERE product_storage_groups.storage_group_id<>EXCLUDED.storage_group_id`, pq.Array(ids), *group)
	return personnelError(err)
}
