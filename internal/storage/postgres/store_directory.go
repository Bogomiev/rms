package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/lib/pq"
	"rms/internal/domain/models"
	"rms/internal/storage"
)

const directoryStoreColumns = `s.id,s.code,s.name,s.address,s.price_type,s.price_type_promo,s.sale_point_tag,s.created_at,s.updated_at,
 s.status,COALESCE(to_char(s.status_date,'YYYY-MM-DD'),''),s.format,s.region_id,s.tu_user_id,s.owner_id,s.hours,s.testing`

// StoreDirectory is the stores directory of the administration: the stores by code, the owners and the users.
func (s *Storage) StoreDirectory(ctx context.Context) (models.StoreDirectory, error) {
	stores, err := s.DirectoryStores(ctx, nil)
	if err != nil {
		return models.StoreDirectory{}, err
	}
	owners, err := s.StoreOwners(ctx)
	if err != nil {
		return models.StoreDirectory{}, err
	}
	regions, err := s.Regions(ctx)
	if err != nil {
		return models.StoreDirectory{}, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT u.id,u.name,COALESCE(COALESCE(NULLIF(p.title,''),p.name),'') FROM users u LEFT JOIN positions p ON p.id=u.position ORDER BY u.name,u.id`)
	if err != nil {
		return models.StoreDirectory{}, err
	}
	defer rows.Close()
	users := []models.StoreDirectoryUser{}
	for rows.Next() {
		var v models.StoreDirectoryUser
		if err := rows.Scan(&v.ID, &v.Name, &v.Position); err != nil {
			return models.StoreDirectory{}, err
		}
		users = append(users, v)
	}
	if err := rows.Err(); err != nil {
		return models.StoreDirectory{}, err
	}
	return models.StoreDirectory{Stores: stores, Owners: owners, Regions: regions, Users: users}, nil
}

// DirectoryStores is the stores of the directory with their special days; ids nil — all the stores.
func (s *Storage) DirectoryStores(ctx context.Context, ids []string) ([]models.DirectoryStore, error) {
	filter, args := "", []any{}
	if ids != nil {
		filter, args = " WHERE s.id=ANY($1::uuid[])", []any{pq.Array(ids)}
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+directoryStoreColumns+" FROM stores s"+filter+" ORDER BY s.code,s.id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result, index := []models.DirectoryStore{}, map[string]int{}
	for rows.Next() {
		var v models.DirectoryStore
		var tu, owner, region sql.NullInt64
		var hours []byte
		if err := rows.Scan(&v.ID, &v.Code, &v.Name, &v.Address, &v.PriceType, &v.PriceTypePromo, &v.SalePointTag, &v.CreatedAt, &v.UpdatedAt,
			&v.Status, &v.StatusDate, &v.Format, &region, &tu, &owner, &hours, &v.Testing); err != nil {
			return nil, err
		}
		v.Store.CreatedAt, v.Store.UpdatedAt = v.CreatedAt, v.UpdatedAt
		if tu.Valid {
			v.TU = &tu.Int64
		}
		if region.Valid {
			v.Region = &region.Int64
		}
		if owner.Valid {
			v.Owner = &owner.Int64
		}
		if len(hours) > 0 {
			var h models.StoreHours
			if err := json.Unmarshal(hours, &h); err != nil {
				return nil, fmt.Errorf("hours of the store %s: %w", v.ID, err)
			}
			v.Hours = &h
		}
		v.SpecialDays = []models.StoreSpecialDay{}
		index[v.ID.String()] = len(result)
		result = append(result, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	days, err := s.db.QueryContext(ctx, `SELECT store_id::text,to_char(day,'YYYY-MM-DD'),is_open,COALESCE(to_char(opens,'HH24:MI'),''),
 COALESCE(to_char(closes,'HH24:MI'),''),reason FROM store_special_days`+strings.Replace(filter, "s.id", "store_id", 1)+` ORDER BY store_id,day`, args...)
	if err != nil {
		return nil, err
	}
	defer days.Close()
	for days.Next() {
		var store string
		var d models.StoreSpecialDay
		if err := days.Scan(&store, &d.Day, &d.Open, &d.Opens, &d.Closes, &d.Reason); err != nil {
			return nil, err
		}
		if i, ok := index[store]; ok {
			result[i].SpecialDays = append(result[i].SpecialDays, d)
		}
	}
	return result, days.Err()
}

// StoreTesting tells whether the store is a testing one; an unknown store — ErrNotFound.
func (s *Storage) StoreTesting(ctx context.Context, id string) (bool, error) {
	var on bool
	err := s.db.QueryRowContext(ctx, "SELECT testing FROM stores WHERE id=$1::uuid", id).Scan(&on)
	return on, personnelError(err)
}

// PatchStores changes the stores (validated by the service): one or several at once. A store not found — ErrNotFound,
// a missing user or owner — ErrConflict.
func (s *Storage) PatchStores(ctx context.Context, ids []string, p models.StorePatch) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var found int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM (SELECT id FROM stores WHERE id=ANY($1::uuid[]) FOR UPDATE) x", pq.Array(ids)).Scan(&found); err != nil {
		return personnelError(err)
	}
	if found != len(ids) {
		return storage.ErrNotFound
	}
	sets, args := []string{"updated_at=NOW()"}, []any{pq.Array(ids)}
	set := func(expr string, v any) {
		args = append(args, v)
		sets = append(sets, fmt.Sprintf(expr, len(args)))
	}
	if p.SalePointTag != nil {
		set("sale_point_tag=$%d", *p.SalePointTag)
	}
	if p.Status != nil {
		set("status=$%d", *p.Status)
		if p.StatusDate == nil && *p.Status == "on" {
			sets = append(sets, "status_date=NULL")
		}
	}
	if p.StatusDate != nil {
		set("status_date=NULLIF($%d,'')::date", *p.StatusDate)
	}
	if p.Format != nil {
		set("format=$%d", *p.Format)
	}
	if p.Testing != nil {
		set("testing=$%d", *p.Testing)
	}
	if p.Region != nil {
		set("region_id=NULLIF($%d::bigint,0)", *p.Region)
	}
	if p.TU != nil {
		set("tu_user_id=NULLIF($%d::bigint,0)", *p.TU)
	}
	if p.Owner != nil {
		set("owner_id=NULLIF($%d::bigint,0)", *p.Owner)
	}
	if p.Hours != nil {
		var hours any
		for _, day := range p.Hours {
			if day != nil {
				b, err := json.Marshal(p.Hours)
				if err != nil {
					return err
				}
				hours = string(b)
				break
			}
		}
		set("hours=$%d::jsonb", hours)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE stores SET "+strings.Join(sets, ",")+" WHERE id=ANY($1::uuid[])", args...); err != nil {
		return personnelError(err)
	}
	if p.SpecialDays != nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM store_special_days WHERE store_id=ANY($1::uuid[])", pq.Array(ids)); err != nil {
			return personnelError(err)
		}
		for _, d := range *p.SpecialDays {
			if _, err := tx.ExecContext(ctx, `INSERT INTO store_special_days(store_id,day,is_open,opens,closes,reason)
 SELECT id,$2::date,$3,NULLIF($4,'')::time,NULLIF($5,'')::time,$6 FROM stores WHERE id=ANY($1::uuid[])`,
				pq.Array(ids), d.Day, d.Open, d.Opens, d.Closes, d.Reason); err != nil {
				return personnelError(err)
			}
		}
	}
	return personnelError(tx.Commit())
}

// Regions is the regions of the stores by name, with the count of their stores.
func (s *Storage) Regions(ctx context.Context) ([]models.Region, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT r.id,r.name,(SELECT count(*) FROM stores s WHERE s.region_id=r.id) FROM regions r ORDER BY r.name,r.id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []models.Region{}
	for rows.Next() {
		var v models.Region
		if err := rows.Scan(&v.ID, &v.Name, &v.Stores); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}

// SaveRegion adds a region (id 0) or renames one; the name is unique — ErrConflict.
func (s *Storage) SaveRegion(ctx context.Context, v models.Region) (models.Region, error) {
	var row *sql.Row
	if v.ID == 0 {
		row = s.db.QueryRowContext(ctx, "INSERT INTO regions(name) VALUES($1) RETURNING id,name,0", v.Name)
	} else {
		row = s.db.QueryRowContext(ctx, "UPDATE regions SET name=$2,updated_at=NOW() WHERE id=$1 RETURNING id,name,(SELECT count(*) FROM stores s WHERE s.region_id=regions.id)", v.ID, v.Name)
	}
	var saved models.Region
	if err := row.Scan(&saved.ID, &saved.Name, &saved.Stores); err != nil {
		return models.Region{}, personnelError(err)
	}
	return saved, nil
}

// DeleteRegion deletes a region no store has (otherwise ErrConflict).
func (s *Storage) DeleteRegion(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM regions WHERE id=$1", id))
}

// StoreOwners is the owners of the stores: the own network first, then the franchisees, by name.
func (s *Storage) StoreOwners(ctx context.Context) ([]models.StoreOwner, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,legal_entity,franchise FROM store_owners ORDER BY franchise,name,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []models.StoreOwner{}
	for rows.Next() {
		var v models.StoreOwner
		if err := rows.Scan(&v.ID, &v.Name, &v.LegalEntity, &v.Franchise); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}

// SaveStoreOwner adds an owner (id 0) or changes one; the name is unique — ErrConflict.
func (s *Storage) SaveStoreOwner(ctx context.Context, v models.StoreOwner) (models.StoreOwner, error) {
	var row *sql.Row
	if v.ID == 0 {
		row = s.db.QueryRowContext(ctx, "INSERT INTO store_owners(name,legal_entity,franchise) VALUES($1,$2,$3) RETURNING id,name,legal_entity,franchise", v.Name, v.LegalEntity, v.Franchise)
	} else {
		row = s.db.QueryRowContext(ctx, "UPDATE store_owners SET name=$2,legal_entity=$3,franchise=$4,updated_at=NOW() WHERE id=$1 RETURNING id,name,legal_entity,franchise", v.ID, v.Name, v.LegalEntity, v.Franchise)
	}
	var saved models.StoreOwner
	if err := row.Scan(&saved.ID, &saved.Name, &saved.LegalEntity, &saved.Franchise); err != nil {
		return models.StoreOwner{}, personnelError(err)
	}
	return saved, nil
}

// DeleteStoreOwner deletes an owner no store has (otherwise ErrConflict).
func (s *Storage) DeleteStoreOwner(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM store_owners WHERE id=$1", id))
}
