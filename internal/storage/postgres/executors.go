package postgres

import (
	"context"

	"github.com/lib/pq"

	"rms/internal/domain/models"
)

// personKey is a name to compare people by: the case, «ё» and the spaces aside (as in MotivationMine).
func personKey(column string) string {
	return `regexp_replace(translate(lower(btrim(` + column + `)),'ё','е'),'\s+',' ','g')`
}

// ExecutorSellers sums the days From..To by the name of a seller: the devices of the stores know the badge, the receipts and
// the temperature checks — the name only. A check signed by the user of a store is nobody's.
func (s *Storage) ExecutorSellers(ctx context.Context, from, to string) ([]models.ExecutorSeller, error) {
	rows, err := s.db.QueryContext(ctx, `WITH d AS (
  SELECT 0 src,seller_name name,store_id,day,0::bigint n,0::numeric amount FROM seller_activity WHERE day BETWEEN $1::date AND $2::date
  UNION ALL SELECT 1,cashier,store_id,date::date,count(*),sum(amount) FROM receipts WHERE date>=$1::date AND date<$2::date+1 GROUP BY 2,3,4
  UNION ALL SELECT 2,c.employee,c.store_id,c.day,count(*),0 FROM temperature_checks c LEFT JOIN users u ON u.id=c.user_id
   WHERE c.day BETWEEN $1::date AND $2::date AND c.employee<>COALESCE(u.name,'') GROUP BY 2,3,4)
 SELECT (array_agg(btrim(d.name) ORDER BY d.src,d.day DESC))[1],COALESCE(array_agg(DISTINCT st.name) FILTER (WHERE st.name IS NOT NULL),'{}'),
  count(DISTINCT d.day) FILTER (WHERE d.src<2),COALESCE(sum(d.n) FILTER (WHERE d.src=1),0),COALESCE(sum(d.amount),0)::float8,
  COALESCE(sum(d.n) FILTER (WHERE d.src=2),0),to_char(max(d.day),'YYYY-MM-DD')
 FROM d LEFT JOIN stores st ON st.id=d.store_id WHERE btrim(d.name)<>'' GROUP BY `+personKey("d.name")+` ORDER BY 5 DESC,1`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.ExecutorSeller{}
	for rows.Next() {
		var v models.ExecutorSeller
		if err := rows.Scan(&v.Name, pq.Array(&v.Stores), &v.Shifts, &v.Receipts, &v.Amount, &v.Checks, &v.Last); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// opensApp tells whether the roles of the user u open the application $n.
func opensApp(n string) string {
	return `EXISTS(SELECT 1 FROM position_roles pr JOIN role_apps ra ON ra.role_id=pr.role_id WHERE pr.position_id=u.position AND ra.app=` + n + `)`
}

// ExecutorPickers lists the pickers — the users whose role opens the picking — with the requests of «Хозснабжение» they
// gathered on the days, by the name; then the names no picker has now.
func (s *Storage) ExecutorPickers(ctx context.Context, from, to string) ([]models.ExecutorPicker, error) {
	rows, err := s.db.QueryContext(ctx, `WITH p AS (SELECT u.id,btrim(u.name) name,u.badge,`+personKey("u.name")+` k FROM users u WHERE `+opensApp("$3")+`),
 d AS (SELECT `+personKey("r.picked_by")+` k,(array_agg(btrim(r.picked_by) ORDER BY r.picked_at DESC))[1] name,count(*) n,COALESCE(sum(i.n),0) positions,COALESCE(sum(i.pieces),0) pieces,to_char(max(r.picked_at),'YYYY-MM-DD') last
 FROM supply_requests r LEFT JOIN LATERAL (SELECT count(*) n,sum(shipped) pieces FROM supply_request_items WHERE request_id=r.id AND shipped>0) i ON true
 WHERE r.picked_at>=$1::date AND r.picked_at<$2::date+1 AND btrim(r.picked_by)<>'' GROUP BY 1)
 SELECT COALESCE(p.id,0),COALESCE(p.badge,''),COALESCE(p.name,d.name),COALESCE(d.n,0),COALESCE(d.positions,0),COALESCE(d.pieces,0),COALESCE(d.last,'')
 FROM p FULL JOIN d ON d.k=p.k ORDER BY 4 DESC,lower(COALESCE(p.name,d.name)),1`, from, to, models.AppSuppliesPicking)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.ExecutorPicker{}
	for rows.Next() {
		var v models.ExecutorPicker
		if err := rows.Scan(&v.ID, &v.Badge, &v.Name, &v.Requests, &v.Positions, &v.Pieces, &v.Last); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// PickerByBadge is the picker with the badge.
func (s *Storage) PickerByBadge(ctx context.Context, badge string) (models.SupplyPickerFound, error) {
	var v models.SupplyPickerFound
	err := s.db.QueryRowContext(ctx, "SELECT u.id,u.name FROM users u WHERE u.badge<>'' AND upper(u.badge)=upper($1) AND "+opensApp("$2"), badge, models.AppSuppliesPicking).Scan(&v.ID, &v.Name)
	return v, personnelError(err)
}

// PickerName is the name of the picker; a user whose role does not open the picking is not found.
func (s *Storage) PickerName(ctx context.Context, id int64) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, "SELECT u.name FROM users u WHERE u.id=$1 AND "+opensApp("$2"), id, models.AppSuppliesPicking).Scan(&name)
	return name, personnelError(err)
}

// PickerNamed tells whether another picker has the name: the requests gathered are known by it.
func (s *Storage) PickerNamed(ctx context.Context, name string, but int64) (bool, error) {
	var v bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users u WHERE u.id<>$2 AND "+personKey("u.name")+"="+personKey("$1::text")+" AND "+opensApp("$3")+")", name, but, models.AppSuppliesPicking).Scan(&v)
	return v, err
}

// SavePicker saves the name and the badge of a picker.
func (s *Storage) SavePicker(ctx context.Context, id int64, in models.PickerInput) error {
	return affected(s.db.ExecContext(ctx, "UPDATE users u SET name=$2,badge=$3,updated_at=NOW() WHERE u.id=$1 AND "+opensApp("$4"), id, in.Name, in.Badge, models.AppSuppliesPicking))
}

// PositionFor is the position for a new executor: the one with the code, else one whose roles open the application and the
// least of the others. The position of the admins is not among them.
func (s *Storage) PositionFor(ctx context.Context, code, app string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT p.id FROM positions p JOIN position_roles pr ON pr.position_id=p.id LEFT JOIN role_apps ra ON ra.role_id=pr.role_id
 WHERE p.name<>'admin' GROUP BY p.id HAVING bool_or(ra.app=$2) ORDER BY p.name<>$1,count(DISTINCT ra.app),p.id LIMIT 1`, code, app).Scan(&id)
	return id, personnelError(err)
}
