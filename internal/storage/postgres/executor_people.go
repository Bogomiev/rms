package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/lib/pq"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

// sellerOf joins the executor (alias ex) of an event or an action of a seller (column — its seller_id).
func sellerOf(ex, column string) string {
	return "(" + ex + ".seller_id=" + column + " OR 'rms-'||" + ex + ".id=" + column + ")"
}

// opensApp tells whether the roles of the user u open the application $n.
func opensApp(n string) string {
	return `EXISTS(SELECT 1 FROM position_roles pr JOIN role_apps ra ON ra.role_id=pr.role_id WHERE pr.position_id=u.position AND ra.app=` + n + `)`
}

// addTechnicians takes the users who got the page of a technician in «Пользователи» into the executors.
func (s *Storage) addTechnicians(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO executors(type,name,user_id,phone) SELECT 'technician',btrim(u.name),u.id,COALESCE(t.phone,'')
 FROM users u LEFT JOIN technicians t ON t.user_id=u.id WHERE btrim(u.name)<>'' AND char_length(u.name)<=200 AND `+opensApp("$1")+`
 AND NOT EXISTS(SELECT 1 FROM executors e WHERE e.user_id=u.id) ON CONFLICT DO NOTHING`, models.AppEquipmentService)
	return err
}

const executorColumns = `e.id,e.type,e.name,COALESCE(e.store_id::text,''),e.post,e.tab_no,e.phone,e.boss_id,e.user_id,e.seller_id IS NOT NULL,e.onec_badge,
 e.badge,COALESCE(to_char(e.badge_at,'YYYY-MM-DD'),''),COALESCE(to_char(e.printed_at,'YYYY-MM-DD'),''),e.blocked,COALESCE(to_char(e.blocked_on,'YYYY-MM-DD'),''),
 ARRAY(SELECT region_id FROM technician_regions WHERE user_id=e.user_id ORDER BY region_id)`

// ExecutorPeople lists the executors by the name with the stores where the sellers came in for the last 90 days; id 0 — all.
func (s *Storage) ExecutorPeople(ctx context.Context, id int64, tz string) ([]models.Executor, error) {
	if err := s.addTechnicians(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `WITH ev AS (SELECT DISTINCT ON (e.id,v.store_id) e.id,v.store_id,v.at,v.kind FROM seller_events v JOIN executors e ON `+sellerOf("e", "v.seller_id")+`
  WHERE v.at>=`+salesNow("$2")+`-interval '90 days' AND ($1::bigint=0 OR e.id=$1) ORDER BY e.id,v.store_id,v.at DESC,v.id DESC),
 pl AS (SELECT id,jsonb_agg(jsonb_build_object('store_id',store_id,'at',to_char(at,'YYYY-MM-DD"T"HH24:MI'),
   'now',kind='in' AND at>=`+salesNow("$2")+`::date) ORDER BY at DESC) places FROM ev GROUP BY id)
 SELECT `+executorColumns+`,COALESCE(pl.places,'[]') FROM executors e LEFT JOIN pl ON pl.id=e.id WHERE ($1::bigint=0 OR e.id=$1) ORDER BY lower(e.name),e.id`, id, tz)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Executor{}
	for rows.Next() {
		v := models.Executor{RegionIDs: []int64{}}
		var places []byte
		if err = rows.Scan(&v.ID, &v.Type, &v.Name, &v.StoreID, &v.Post, &v.TabNo, &v.Phone, &v.BossID, &v.UserID, &v.OneC, &v.OneCBadge,
			&v.Badge, &v.BadgeAt, &v.PrintedAt, &v.Blocked, &v.BlockedOn, pq.Array(&v.RegionIDs), &places); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(places, &v.Places); err != nil {
			return nil, err
		}
		if v.RegionIDs == nil {
			v.RegionIDs = []int64{}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ExecutorChoices are the open stores and the users the card of an executor chooses from.
func (s *Storage) ExecutorChoices(ctx context.Context) ([]models.ExecutorStore, []models.ExecutorUser, error) {
	stores, users := []models.ExecutorStore{}, []models.ExecutorUser{}
	rows, err := s.db.QueryContext(ctx, "SELECT s.id::text,s.name,s.tu_user_id FROM stores s WHERE NOT "+closedStore("s")+" AND s.status<>'arch' ORDER BY NULLIF(substring(s.name from '^[0-9]+'),'')::bigint NULLS LAST,s.name")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v models.ExecutorStore
		if err = rows.Scan(&v.ID, &v.Name, &v.TUID); err != nil {
			return nil, nil, err
		}
		stores = append(stores, v)
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	people, err := s.db.QueryContext(ctx, "SELECT u.id,u.name,COALESCE(NULLIF(p.title,''),p.name,'') FROM users u LEFT JOIN positions p ON p.id=u.position ORDER BY lower(u.name),u.id")
	if err != nil {
		return nil, nil, err
	}
	defer people.Close()
	for people.Next() {
		var v models.ExecutorUser
		if err = people.Scan(&v.ID, &v.Name, &v.Position); err != nil {
			return nil, nil, err
		}
		users = append(users, v)
	}
	return stores, users, people.Err()
}

// AddExecutor keeps a new executor with the badge ("" — none).
func (s *Storage) AddExecutor(ctx context.Context, in models.ExecutorInput, badge, today string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `INSERT INTO executors(type,name,store_id,post,tab_no,phone,boss_id,user_id,blocked,blocked_on,badge,badge_at)
 VALUES($1,$2,NULLIF($3,'')::uuid,$4,$5,$6,$7,$8,$9,CASE WHEN $9 THEN $11::date END,$10,CASE WHEN $10<>'' THEN $11::date END) RETURNING id`,
		in.Type, in.Name, in.StoreID, in.Post, in.TabNo, in.Phone, in.BossID, in.UserID, in.Blocked, badge, today).Scan(&id)
	return id, personnelError(err)
}

// SaveExecutor saves the card. The user of a technician follows it: the name, and a blocked one does not sign in.
func (s *Storage) SaveExecutor(ctx context.Context, id int64, in models.ExecutorInput, today string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var was bool
	if err = tx.QueryRowContext(ctx, "SELECT blocked FROM executors WHERE id=$1 FOR UPDATE", id).Scan(&was); err != nil {
		return personnelError(err)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE executors SET type=$2,name=$3,store_id=NULLIF($4,'')::uuid,post=$5,tab_no=$6,phone=$7,boss_id=$8,user_id=$9,
 blocked=$10,blocked_on=CASE WHEN $10 THEN COALESCE(blocked_on,$11::date) END WHERE id=$1`,
		id, in.Type, in.Name, in.StoreID, in.Post, in.TabNo, in.Phone, in.BossID, in.UserID, in.Blocked, today); err != nil {
		return personnelError(err)
	}
	if in.Type == models.ExecutorTechnicianType && was != in.Blocked {
		if _, err = tx.ExecContext(ctx, "UPDATE users SET login_blocked_until=CASE WHEN $2 THEN '2999-01-01'::timestamptz END,updated_at=NOW() WHERE id=$1", in.UserID, in.Blocked); err != nil {
			return personnelError(err)
		}
	}
	return personnelError(tx.Commit())
}

// DeleteExecutor deletes the executor; its schedule and timesheets go too.
func (s *Storage) DeleteExecutor(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM executors WHERE id=$1", id))
}

// TechnicianBusy tells whether the technician has requests to do.
func (s *Storage) TechnicianBusy(ctx context.Context, user int64) (bool, error) {
	var v bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM equipment_requests WHERE technician_id=$1 AND status<>'done')", user).Scan(&v)
	return v, err
}

// SetBadge gives the executor a new badge, not printed yet.
func (s *Storage) SetBadge(ctx context.Context, id int64, badge, today string) error {
	return affected(s.db.ExecContext(ctx, "UPDATE executors SET badge=$2,badge_at=$3::date,printed_at=NULL WHERE id=$1", id, badge, today))
}

// BadgesPrinted marks the badges printed.
func (s *Storage) BadgesPrinted(ctx context.Context, ids []int64, today string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE executors SET printed_at=$2::date WHERE id=ANY($1::bigint[])", pq.Array(ids), today)
	return err
}

// EnsureSeller finds the executor of a seller of a store or makes one, and tells whether the seller is blocked (a deleted one
// of RMS too). A seller made by hand without 1C is taken for the seller of 1C of the same name when it is the only one.
// The store is set once ("" — not known here), the user and the badge of 1C — as they come ("" — not known).
func (s *Storage) EnsureSeller(ctx context.Context, in models.OneCSeller, store, badge string) (bool, error) {
	var id int64
	var blocked bool
	err := s.db.QueryRowContext(ctx, `UPDATE executors e SET store_id=COALESCE(store_id,NULLIF($2,'')::uuid),onec_user_id=COALESCE(NULLIF($3,''),onec_user_id),
 onec_badge=COALESCE(NULLIF($4,''),onec_badge) WHERE `+sellerOf("e", "$1")+` RETURNING id,blocked`, in.ID, store, in.UserID, badge).Scan(&id, &blocked)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return blocked, personnelError(err)
	}
	if len(in.ID) > 4 && in.ID[:4] == "rms-" {
		return true, nil
	}
	err = s.db.QueryRowContext(ctx, `UPDATE executors SET seller_id=$1,store_id=COALESCE(store_id,NULLIF($2,'')::uuid),onec_user_id=$3,onec_badge=$4
 WHERE id=(SELECT min(id) FROM executors WHERE type='seller' AND seller_id IS NULL AND `+personKey("name")+"="+personKey("$5::text")+` HAVING count(*)=1) RETURNING blocked`,
		in.ID, store, in.UserID, badge, in.Name).Scan(&blocked)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return blocked, personnelError(err)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO executors(type,name,store_id,seller_id,onec_user_id,onec_badge)
 SELECT 'seller',COALESCE(NULLIF(btrim($5::text),''),$1),(SELECT id FROM stores WHERE id=NULLIF($2,'')::uuid),$1,$3,$4 ON CONFLICT DO NOTHING`, in.ID, store, in.UserID, badge, in.Name)
	return false, personnelError(err)
}

// AdminSeller is the user as a seller, with the user of 1C of the executor linked to the user.
func (s *Storage) AdminSeller(ctx context.Context, user int64) (models.OneCSeller, error) {
	var v models.OneCSeller
	err := s.db.QueryRowContext(ctx, `SELECT $2::text||u.id,COALESCE(NULLIF(btrim(u.name),''),'Администратор'),COALESCE(e.onec_user_id,'')
 FROM users u LEFT JOIN executors e ON e.user_id=u.id WHERE u.id=$1`, user, models.AdminSellerPrefix).Scan(&v.ID, &v.Name, &v.UserID)
	return v, personnelError(err)
}

// SellerByBadge is the seller with the badge: made by RMS, or the one of 1C seen before. The badge of 1C does not work after
// RMS made another one, own tells which it is.
func (s *Storage) SellerByBadge(ctx context.Context, badge string) (seller models.OneCSeller, blocked, own, reissued bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE(seller_id,'rms-'||id),name,onec_user_id,blocked,upper(badge)=upper($1),badge<>'' FROM executors
 WHERE type='seller' AND (badge<>'' AND upper(badge)=upper($1) OR onec_badge<>'' AND upper(onec_badge)=upper($1)) ORDER BY upper(badge)=upper($1) DESC,blocked,id LIMIT 1`, badge).
		Scan(&seller.ID, &seller.Name, &seller.UserID, &blocked, &own, &reissued)
	if errors.Is(err, sql.ErrNoRows) {
		return seller, false, false, false, storage.ErrNotFound
	}
	return seller, blocked, own, reissued && !own, err
}
