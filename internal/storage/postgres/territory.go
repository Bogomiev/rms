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
