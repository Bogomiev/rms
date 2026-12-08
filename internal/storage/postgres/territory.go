package postgres

import (
	"context"

	"github.com/lib/pq"
	"rms/internal/domain/models"
	"rms/internal/storage"
)

// AddSellerEvent records a seller coming in or out of a store, at the time of the stores (tz): now, or the time given
// (in.At); an unknown store is not found.
func (s *Storage) AddSellerEvent(ctx context.Context, in models.SellerEvent, user int64, tz string) error {
	res, err := s.db.ExecContext(ctx, `INSERT INTO seller_events(store_id,seller_id,seller_name,user_id,kind,at)
 SELECT id,$2,$3,NULLIF($4,0),$5,COALESCE($7::timestamptz AT TIME ZONE $6,`+salesNow("$6")+`) FROM stores WHERE id=$1::uuid`, in.StoreID, in.SellerID, in.SellerName, user, in.Kind, tz, in.At)
	if err != nil {
		return personnelError(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = storage.ErrNotFound
		}
		return err
	}
	return nil
}

// FavoriteStores is the list of the favourite stores of a user (in the order they were added).
func (s *Storage) FavoriteStores(ctx context.Context, user int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT store_id::text FROM user_favorite_stores WHERE user_id=$1 ORDER BY created_at,store_id", user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// SetFavoriteStores replaces the favourite stores of a user; the stores already there keep their place, unknown ones
// are left out.
func (s *Storage) SetFavoriteStores(ctx context.Context, user int64, stores []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM user_favorite_stores WHERE user_id=$1 AND NOT store_id=ANY($2::uuid[])", user, pq.Array(stores)); err != nil {
		return personnelError(err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO user_favorite_stores(user_id,store_id)
 SELECT $1,id FROM stores WHERE id=ANY($2::uuid[]) ON CONFLICT DO NOTHING`, user, pq.Array(stores)); err != nil {
		return personnelError(err)
	}
	return personnelError(tx.Commit())
}

// AddSellerActivity records an action of a seller on a device of a store, at the time of the stores (tz): now, or the
// time given (in.At); the latest one of the day stays. An unknown store is not found.
func (s *Storage) AddSellerActivity(ctx context.Context, in models.SellerEvent, tz string) error {
	res, err := s.db.ExecContext(ctx, `INSERT INTO seller_activity(store_id,seller_id,seller_name,day,last_at)
 SELECT st.id,$2,$3,t.at::date,t.at FROM stores st,(SELECT COALESCE($5::timestamptz AT TIME ZONE $4,`+salesNow("$4")+`) AS at) t WHERE st.id=$1::uuid
 ON CONFLICT (store_id,seller_id,day) DO UPDATE SET last_at=GREATEST(seller_activity.last_at,EXCLUDED.last_at),seller_name=EXCLUDED.seller_name`,
		in.StoreID, in.SellerID, in.SellerName, tz, in.At)
	if err != nil {
		return personnelError(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = storage.ErrNotFound
		}
		return err
	}
	return nil
}

// CloseSellers goes out the sellers still in the stores (the last event of the last week is «in»): at the time of
// their last activity of the day they came in, at least the time they came in, at most now (the time of the stores).
// It returns how many sellers it went out.
func (s *Storage) CloseSellers(ctx context.Context, tz string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `WITH now_local AS (SELECT `+salesNow("$1")+` AS at),
 last AS (SELECT DISTINCT ON (e.store_id,e.seller_id) e.store_id,e.seller_id,e.seller_name,e.kind,e.at FROM seller_events e,now_local n
  WHERE e.at>=n.at-interval '7 days' ORDER BY e.store_id,e.seller_id,e.at DESC,e.id DESC)
 INSERT INTO seller_events(store_id,seller_id,seller_name,user_id,kind,at)
 SELECT l.store_id,l.seller_id,l.seller_name,NULL,'out',LEAST(GREATEST(l.at,COALESCE(a.last_at,l.at)),n.at)
 FROM last l CROSS JOIN now_local n
 LEFT JOIN seller_activity a ON a.store_id=l.store_id AND a.seller_id=l.seller_id AND a.day=l.at::date
 WHERE l.kind='in' AND l.at<=n.at`, tz)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
