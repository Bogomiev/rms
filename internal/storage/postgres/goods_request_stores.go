package postgres

import (
	"context"
	"database/sql"
	"encoding/json"

	"rms/internal/domain/models"
)

// GoodsRequestStores lists the stores of «АРМ товароведа» with their managers (the archived ones and those closed in
// 1C left out) and the managers: the users a role of whose position opens the application, and those assigned.
func (s *Storage) GoodsRequestStores(ctx context.Context) ([]models.RequestStore, []models.RequestManager, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id::text,code,name,merchandiser_id FROM stores WHERE status<>'arch' AND name NOT LIKE 'ЯЯЯ%' ORDER BY name,code`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	stores := []models.RequestStore{}
	for rows.Next() {
		var v models.RequestStore
		var m sql.NullInt64
		if err = rows.Scan(&v.ID, &v.Code, &v.Name, &m); err != nil {
			return nil, nil, err
		}
		if m.Valid {
			id := m.Int64
			v.Merchandiser = &id
		}
		stores = append(stores, v)
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT u.id,u.name FROM users u WHERE EXISTS(SELECT 1 FROM position_roles pr JOIN role_apps ra ON ra.role_id=pr.role_id
 WHERE pr.position_id=u.position AND ra.app=$1) OR EXISTS(SELECT 1 FROM stores s WHERE s.merchandiser_id=u.id) ORDER BY u.name,u.id`, models.AppMerchandiser)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	managers := []models.RequestManager{}
	for rows.Next() {
		var v models.RequestManager
		if err = rows.Scan(&v.ID, &v.Name); err != nil {
			return nil, nil, err
		}
		managers = append(managers, v)
	}
	return stores, managers, rows.Err()
}

// SetStoreMerchandiser assigns a store to a manager (nil — not assigned); an unknown store is not found.
func (s *Storage) SetStoreMerchandiser(ctx context.Context, store string, user *int64) error {
	return affected(s.db.ExecContext(ctx, "UPDATE stores SET merchandiser_id=$2 WHERE id=$1::uuid", store, user))
}

// GoodsRequestSettings gives the settings of a user in «Заявки» (nil — not changed yet).
func (s *Storage) GoodsRequestSettings(ctx context.Context, user int64) (*models.RequestSettings, error) {
	var raw []byte
	if err := s.db.QueryRowContext(ctx, "SELECT merchandiser_settings FROM users WHERE id=$1", user).Scan(&raw); err != nil {
		return nil, personnelError(err)
	}
	if raw == nil {
		return nil, nil
	}
	var v models.RequestSettings
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

// SetGoodsRequestSettings replaces the settings of a user in «Заявки».
func (s *Storage) SetGoodsRequestSettings(ctx context.Context, user int64, v models.RequestSettings) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return affected(s.db.ExecContext(ctx, "UPDATE users SET merchandiser_settings=$2::jsonb WHERE id=$1", user, string(raw)))
}

// GoodsRequestHistory lists the changes of a request, the oldest first.
func (s *Storage) GoodsRequestHistory(ctx context.Context, id int64) ([]models.RequestEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT h.status,COALESCE(u.name,''),to_char(h.at,'YYYY-MM-DD"T"HH24:MI:SS'),COALESCE(r.code,'') FROM markdown_history h
 LEFT JOIN users u ON u.id=h.user_id LEFT JOIN request_rules r ON r.id=h.rule_id WHERE h.markdown_id=$1 ORDER BY h.at,h.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.RequestEvent{}
	for rows.Next() {
		var v models.RequestEvent
		if err = rows.Scan(&v.Status, &v.By, &v.At, &v.Rule); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
