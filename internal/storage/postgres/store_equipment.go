package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

// EquipmentStores lists the stores by code with the number of their units of equipment by type.
func (s *Storage) EquipmentStores(ctx context.Context) ([]models.EquipmentStore, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.id::text,s.code,s.name,s.address,
 COALESCE(jsonb_object_agg(e.type_id,e.n) FILTER (WHERE e.type_id IS NOT NULL),'{}'::jsonb)::text
 FROM stores s LEFT JOIN (SELECT store_id,type_id,count(*) n FROM store_equipment GROUP BY store_id,type_id) e ON e.store_id=s.id
 WHERE NOT `+closedStore("s")+`
 GROUP BY s.id ORDER BY s.code,s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.EquipmentStore{}
	for rows.Next() {
		var v models.EquipmentStore
		var counts string
		if err = rows.Scan(&v.ID, &v.Code, &v.Name, &v.Address, &counts); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(counts), &v.Counts); err != nil {
			return nil, err
		}
		for _, n := range v.Counts {
			v.Total += n
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

const storeEquipmentColumns = "id,store_id::text,type_id,model_id,no,name,shelves,inv_no,place"

func scanStoreEquipment(row interface{ Scan(...any) error }) (models.StoreEquipment, error) {
	var v models.StoreEquipment
	err := row.Scan(&v.ID, &v.StoreID, &v.TypeID, &v.ModelID, &v.No, &v.Name, &v.Shelves, &v.InvNo, &v.Place)
	return v, err
}

// StoreEquipment lists the units of a store by type and number; an unknown store is not found.
func (s *Storage) StoreEquipment(ctx context.Context, store string) ([]models.StoreEquipment, error) {
	var exists bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM stores WHERE id=$1::uuid)", store).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, storage.ErrNotFound
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+storeEquipmentColumns+" FROM store_equipment WHERE store_id=$1::uuid ORDER BY type_id,no", store)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.StoreEquipment{}
	for rows.Next() {
		v, err := scanStoreEquipment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// AddStoreEquipment adds a unit to a store with the next number among the units of its type there; the store
// row is locked so two units added at once get different numbers. An unknown store or model is invalid.
func (s *Storage) AddStoreEquipment(ctx context.Context, in models.StoreEquipmentInput) (models.StoreEquipment, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return models.StoreEquipment{}, err
	}
	defer tx.Rollback()
	var locked string
	if err = tx.QueryRowContext(ctx, "SELECT id FROM stores WHERE id=$1::uuid FOR UPDATE", in.StoreID).Scan(&locked); err != nil {
		return models.StoreEquipment{}, invalidWhenMissing(err)
	}
	var typeID int64
	if err = tx.QueryRowContext(ctx, "SELECT type_id FROM equipment_models WHERE id=$1", in.ModelID).Scan(&typeID); err != nil {
		return models.StoreEquipment{}, invalidWhenMissing(err)
	}
	v, err := scanStoreEquipment(tx.QueryRowContext(ctx, `INSERT INTO store_equipment(store_id,type_id,model_id,no,shelves,inv_no,place,name)
 SELECT $1::uuid,$2,$3,COALESCE(max(no),0)+1,$4,$5,$6,$7 FROM store_equipment WHERE store_id=$1::uuid AND type_id=$2
 RETURNING `+storeEquipmentColumns, in.StoreID, typeID, in.ModelID, in.Shelves, in.InvNo, in.Place, in.Name))
	if err != nil {
		return models.StoreEquipment{}, personnelError(err)
	}
	return v, personnelError(tx.Commit())
}

// SaveStoreEquipment saves a unit: another model of the same type, its name, shelves, inventory number and place.
func (s *Storage) SaveStoreEquipment(ctx context.Context, id int64, in models.StoreEquipmentInput) error {
	var unitType int64
	if err := s.db.QueryRowContext(ctx, "SELECT type_id FROM store_equipment WHERE id=$1", id).Scan(&unitType); err != nil {
		return personnelError(err)
	}
	var modelType int64
	if err := s.db.QueryRowContext(ctx, "SELECT type_id FROM equipment_models WHERE id=$1", in.ModelID).Scan(&modelType); err != nil {
		return invalidWhenMissing(err)
	}
	if modelType != unitType {
		return storage.ErrInvalid
	}
	return affected(s.db.ExecContext(ctx, "UPDATE store_equipment SET model_id=$2,shelves=$3,inv_no=$4,place=$5,name=$6 WHERE id=$1", id, in.ModelID, in.Shelves, in.InvNo, in.Place, in.Name))
}

func (s *Storage) DeleteStoreEquipment(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM store_equipment WHERE id=$1", id))
}

// invalidWhenMissing reports a missing referenced row (a store or a model of the request) as invalid input.
func invalidWhenMissing(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return storage.ErrInvalid
	}
	return personnelError(err)
}
