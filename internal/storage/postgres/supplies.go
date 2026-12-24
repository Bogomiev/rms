package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"time"

	"github.com/lib/pq"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

// supplyLock serializes the changes of the schedule of «Хозснабжение» (the windows and the requests made by them).
const supplyLock = "SELECT pg_advisory_xact_lock(714206958)"

// supplyScheduleTx runs a change of the schedule under its lock.
func (s *Storage) supplyScheduleTx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, supplyLock); err != nil {
		return err
	}
	if err = f(tx); err != nil {
		return err
	}
	return personnelError(tx.Commit())
}

// UserName is the name of a user.
func (s *Storage) UserName(ctx context.Context, id int64) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, "SELECT name FROM users WHERE id=$1", id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", storage.ErrNotFound
	}
	return name, err
}

/* ---------- the positions ---------- */

type supplyQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func supplyCatalog(ctx context.Context, q supplyQuerier) (models.SupplyCatalog, error) {
	out := models.SupplyCatalog{Categories: []models.SupplyCategory{}, Items: []models.SupplyItem{}}
	rows, err := q.QueryContext(ctx, "SELECT id,name,icon FROM supply_categories ORDER BY position,id")
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var v models.SupplyCategory
		if err = rows.Scan(&v.ID, &v.Name, &v.Icon); err != nil {
			return out, err
		}
		out.Categories = append(out.Categories, v)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows.Close()
	items, err := q.QueryContext(ctx, `SELECT i.id,i.category_id,i.name,i.unit,i.pack,i.max_quantity,i.note,i.rest_required,i.active,i.kit,
 COALESCE(to_char(i.photo_at,'YYYYMMDDHH24MISSMS'),''),EXISTS(SELECT 1 FROM supply_request_items r WHERE r.item_id=i.id AND (r.ordered>0 OR r.to_ship>0))
 FROM supply_items i JOIN supply_categories c ON c.id=i.category_id ORDER BY c.position,c.id,i.id`)
	if err != nil {
		return out, err
	}
	defer items.Close()
	for items.Next() {
		var v models.SupplyItem
		if err = items.Scan(&v.ID, &v.CategoryID, &v.Name, &v.Unit, &v.Pack, &v.Max, &v.Note, &v.RestRequired, &v.Active, &v.Kit, &v.Photo, &v.Used); err != nil {
			return out, err
		}
		out.Items = append(out.Items, v)
	}
	return out, items.Err()
}

// SupplyCatalog is the categories in their order and the positions by them.
func (s *Storage) SupplyCatalog(ctx context.Context) (models.SupplyCatalog, error) {
	return supplyCatalog(ctx, s.db)
}

// SaveSupplyCategory adds a category at the end (id 0) or changes one.
func (s *Storage) SaveSupplyCategory(ctx context.Context, id int64, name, icon string) (int64, error) {
	if id != 0 {
		return id, affected(s.db.ExecContext(ctx, "UPDATE supply_categories SET name=$2,icon=$3 WHERE id=$1", id, name, icon))
	}
	err := s.db.QueryRowContext(ctx, `INSERT INTO supply_categories(name,icon,position)
 VALUES($1,$2,(SELECT COALESCE(max(position),0)+1 FROM supply_categories)) RETURNING id`, name, icon).Scan(&id)
	return id, personnelError(err)
}

// MoveSupplyCategory swaps a category with the one above (by -1) or below (by 1).
func (s *Storage) MoveSupplyCategory(ctx context.Context, id int64, by int) error {
	return s.supplyScheduleTx(ctx, func(tx *sql.Tx) error {
		var ids []int64
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(array_agg(id ORDER BY position,id),'{}') FROM supply_categories").Scan(pq.Array(&ids)); err != nil {
			return err
		}
		i := slices.Index(ids, id)
		if i < 0 {
			return storage.ErrNotFound
		}
		if i+by < 0 || i+by >= len(ids) {
			return storage.ErrConflict
		}
		ids[i], ids[i+by] = ids[i+by], ids[i]
		_, err := tx.ExecContext(ctx, `UPDATE supply_categories c SET position=o.n FROM unnest($1::bigint[]) WITH ORDINALITY o(id,n) WHERE o.id=c.id`, pq.Array(ids))
		return err
	})
}

// DeleteSupplyCategory removes an empty category.
func (s *Storage) DeleteSupplyCategory(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM supply_categories WHERE id=$1", id))
}

// SaveSupplyItem adds (id 0) or changes a position with its photo.
func (s *Storage) SaveSupplyItem(ctx context.Context, id int64, in models.SupplyItemInput) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if id == 0 {
		err = tx.QueryRowContext(ctx, `INSERT INTO supply_items(category_id,name,unit,pack,max_quantity,note,rest_required,active) VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`,
			in.CategoryID, in.Name, in.Unit, in.Pack, in.Max, in.Note, in.RestRequired, in.Active).Scan(&id)
	} else {
		// A changed pack rounds the quantity of the typical set up to it.
		err = affected(tx.ExecContext(ctx, `UPDATE supply_items SET category_id=$2,name=$3,unit=$4,pack=$5,max_quantity=$6,note=$7,rest_required=$8,active=$9,kit=(kit+$5-1)/$5*$5 WHERE id=$1`,
			id, in.CategoryID, in.Name, in.Unit, in.Pack, in.Max, in.Note, in.RestRequired, in.Active))
	}
	if err != nil {
		return 0, personnelError(err)
	}
	if in.Photo != nil {
		if len(*in.Photo) == 0 {
			_, err = tx.ExecContext(ctx, "UPDATE supply_items SET photo=NULL,photo_type='',photo_at=NULL WHERE id=$1", id)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE supply_items SET photo=$2,photo_type=$3,photo_at=clock_timestamp() WHERE id=$1", id, *in.Photo, in.PhotoType)
		}
		if err != nil {
			return 0, personnelError(err)
		}
	}
	return id, personnelError(tx.Commit())
}

// PatchSupplyItem changes the switches and the typical set of a position.
func (s *Storage) PatchSupplyItem(ctx context.Context, id int64, change func(models.SupplyItem) (models.SupplyItem, error)) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var v models.SupplyItem
	err = tx.QueryRowContext(ctx, "SELECT id,pack,max_quantity,rest_required,active,kit FROM supply_items WHERE id=$1 FOR UPDATE", id).Scan(&v.ID, &v.Pack, &v.Max, &v.RestRequired, &v.Active, &v.Kit)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.ErrNotFound
	}
	if err != nil {
		return err
	}
	if v, err = change(v); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE supply_items SET rest_required=$2,active=$3,kit=$4 WHERE id=$1", id, v.RestRequired, v.Active, v.Kit); err != nil {
		return personnelError(err)
	}
	return personnelError(tx.Commit())
}

// DeleteSupplyItem removes a position no request has (a rest told without an order goes with it).
func (s *Storage) DeleteSupplyItem(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM supply_request_items WHERE item_id=$1 AND ordered=0 AND to_ship=0", id); err != nil {
		return err
	}
	if err = affected(tx.ExecContext(ctx, "DELETE FROM supply_items WHERE id=$1", id)); err != nil {
		return err
	}
	return personnelError(tx.Commit())
}

func (s *Storage) SupplyPhoto(ctx context.Context, id int64) (models.SupplyPhoto, error) {
	var v models.SupplyPhoto
	err := s.db.QueryRowContext(ctx, "SELECT photo_type,photo FROM supply_items WHERE id=$1 AND photo IS NOT NULL", id).Scan(&v.Type, &v.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return v, storage.ErrNotFound
	}
	return v, err
}

/* ---------- the schedule ---------- */

// SupplyGroups is the groups with their stores and the stores to choose from (the closed ones aside).
func (s *Storage) SupplyGroups(ctx context.Context) ([]models.SupplyGroup, []models.SupplyStore, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.id::text,s.name,COALESCE(s.supply_group_id,0),EXISTS(SELECT 1 FROM supply_requests r WHERE r.store_id=s.id)
 FROM stores s WHERE NOT `+closedStore("s")+` ORDER BY NULLIF(substring(s.name from '^[0-9]+'),'')::bigint NULLS LAST,s.name`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	stores, byGroup := []models.SupplyStore{}, map[int64][]string{}
	for rows.Next() {
		var v models.SupplyStore
		if err = rows.Scan(&v.ID, &v.Name, &v.GroupID, &v.Requests); err != nil {
			return nil, nil, err
		}
		stores = append(stores, v)
		if v.GroupID != 0 {
			byGroup[v.GroupID] = append(byGroup[v.GroupID], v.ID)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	rows.Close()
	list, err := s.db.QueryContext(ctx, `SELECT g.id,g.name,g.weekly,g.order_day,g.delivery_day,ARRAY(SELECT to_char(d,'YYYY-MM-DD') FROM unnest(g.skipped) d ORDER BY d),
 EXISTS(SELECT 1 FROM supply_windows w WHERE w.group_id=g.id AND w.nominal IS NULL),
 EXISTS(SELECT 1 FROM supply_windows w JOIN supply_requests r ON r.window_id=w.id WHERE w.group_id=g.id) FROM supply_groups g ORDER BY g.id`)
	if err != nil {
		return nil, nil, err
	}
	defer list.Close()
	groups := []models.SupplyGroup{}
	for list.Next() {
		v := models.SupplyGroup{Skipped: []string{}, Stores: []string{}}
		if err = list.Scan(&v.ID, &v.Name, &v.Weekly, &v.OrderDay, &v.DeliveryDay, pq.Array(&v.Skipped), &v.Windows, &v.Requests); err != nil {
			return nil, nil, err
		}
		if ids := byGroup[v.ID]; ids != nil {
			v.Stores = ids
		}
		groups = append(groups, v)
	}
	return groups, stores, list.Err()
}

// SaveSupplyGroup adds (id 0) or changes a group and its stores. A changed order of the requests drops the windows
// after today and the cancelled days (the requests stay).
func (s *Storage) SaveSupplyGroup(ctx context.Context, id int64, in models.SupplyGroupInput, today string) (int64, error) {
	err := s.supplyScheduleTx(ctx, func(tx *sql.Tx) error {
		if len(in.Stores) > 0 {
			var known int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM stores WHERE id=ANY($1::uuid[])", pq.Array(in.Stores)).Scan(&known); err != nil {
				return err
			}
			if known != len(in.Stores) {
				return storage.ErrInvalid
			}
		}
		if id == 0 {
			if err := tx.QueryRowContext(ctx, "INSERT INTO supply_groups(name,weekly,order_day,delivery_day) VALUES($1,$2,$3,$4) RETURNING id", in.Name, in.Weekly, in.OrderDay, in.DeliveryDay).Scan(&id); err != nil {
				return personnelError(err)
			}
		} else {
			var weekly bool
			var order, delivery int
			err := tx.QueryRowContext(ctx, "SELECT weekly,order_day,delivery_day FROM supply_groups WHERE id=$1 FOR UPDATE", id).Scan(&weekly, &order, &delivery)
			if errors.Is(err, sql.ErrNoRows) {
				return storage.ErrNotFound
			}
			if err != nil {
				return err
			}
			if weekly != in.Weekly || in.Weekly && (order != in.OrderDay || delivery != in.DeliveryDay) {
				if _, err = tx.ExecContext(ctx, "DELETE FROM supply_windows w WHERE group_id=$1 AND date_from>$2::date AND NOT EXISTS(SELECT 1 FROM supply_requests r WHERE r.window_id=w.id)", id, today); err != nil {
					return err
				}
				if _, err = tx.ExecContext(ctx, "UPDATE supply_groups SET skipped='{}' WHERE id=$1", id); err != nil {
					return err
				}
			}
			if _, err = tx.ExecContext(ctx, "UPDATE supply_groups SET name=$2,weekly=$3,order_day=$4,delivery_day=$5 WHERE id=$1", id, in.Name, in.Weekly, in.OrderDay, in.DeliveryDay); err != nil {
				return personnelError(err)
			}
		}
		// A closed store is not in the list of the office: it keeps its group.
		if _, err := tx.ExecContext(ctx, "UPDATE stores s SET supply_group_id=NULL WHERE supply_group_id=$1 AND NOT id=ANY($2::uuid[]) AND NOT "+closedStore("s"), id, pq.Array(in.Stores)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE stores SET supply_group_id=$1 WHERE id=ANY($2::uuid[]) AND supply_group_id IS DISTINCT FROM $1", id, pq.Array(in.Stores))
		return err
	})
	return id, err
}

// DeleteSupplyGroup removes a group without dates set by the office and without requests.
func (s *Storage) DeleteSupplyGroup(ctx context.Context, id int64) error {
	return s.supplyScheduleTx(ctx, func(tx *sql.Tx) error {
		var busy bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM supply_windows w WHERE w.group_id=$1 AND (w.nominal IS NULL OR EXISTS(SELECT 1 FROM supply_requests r WHERE r.window_id=w.id)))`, id).Scan(&busy); err != nil {
			return err
		}
		if busy {
			return storage.ErrConflict
		}
		return affected(tx.ExecContext(ctx, "DELETE FROM supply_groups WHERE id=$1", id))
	})
}

// RestoreSupplyDay takes a day out of the cancelled ones.
func (s *Storage) RestoreSupplyDay(ctx context.Context, group int64, day string) error {
	return s.supplyScheduleTx(ctx, func(tx *sql.Tx) error {
		return affected(tx.ExecContext(ctx, "UPDATE supply_groups SET skipped=array_remove(skipped,$2::date) WHERE id=$1 AND $2::date=ANY(skipped)", group, day))
	})
}

const supplyWindowColumns = `w.id,w.group_id,to_char(w.date_from,'YYYY-MM-DD'),to_char(w.date_to,'YYYY-MM-DD'),COALESCE(to_char(w.deliver_by,'YYYY-MM-DD'),''),COALESCE(to_char(w.nominal,'YYYY-MM-DD'),'')`

// SupplyWindows is the windows beginning in the period.
func (s *Storage) SupplyWindows(ctx context.Context, from, to string) ([]models.SupplyWindow, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+supplyWindowColumns+`,count(r.id),count(r.id) FILTER (WHERE r.status>0)
 FROM supply_windows w LEFT JOIN supply_requests r ON r.window_id=w.id WHERE w.date_from BETWEEN $1::date AND $2::date GROUP BY w.id ORDER BY w.date_from,w.id`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.SupplyWindow{}
	for rows.Next() {
		var v models.SupplyWindow
		if err = rows.Scan(&v.ID, &v.GroupID, &v.From, &v.To, &v.Deliver, &v.Nominal, &v.Requests, &v.Submitted); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// supplyWindowFree: no other window of the group in the same month (a monthly one) or on the same days.
func supplyWindowFree(ctx context.Context, tx *sql.Tx, w models.SupplyWindow) (bool, error) {
	var busy bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM supply_windows WHERE group_id=$1 AND id<>$2 AND
 (date_from<=$4::date AND date_to>=$3::date OR $5 AND date_trunc('month',date_from)=date_trunc('month',$3::date)))`, w.GroupID, w.ID, w.From, w.To, w.Nominal == "").Scan(&busy)
	return !busy, err
}

// AddSupplyWindows adds the windows of a monthly group: the first one must be free, the next busy ones are left out.
func (s *Storage) AddSupplyWindows(ctx context.Context, list []models.SupplyWindow) (int, error) {
	added := 0
	err := s.supplyScheduleTx(ctx, func(tx *sql.Tx) error {
		for i, w := range list {
			if i == 0 {
				var weekly bool
				err := tx.QueryRowContext(ctx, "SELECT weekly FROM supply_groups WHERE id=$1", w.GroupID).Scan(&weekly)
				if errors.Is(err, sql.ErrNoRows) {
					return storage.ErrNotFound
				}
				if err != nil {
					return err
				}
				if weekly {
					return storage.ErrConflict
				}
			}
			free, err := supplyWindowFree(ctx, tx, w)
			if err != nil {
				return err
			}
			if !free {
				if i == 0 {
					return storage.ErrConflict
				}
				continue
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO supply_windows(group_id,date_from,date_to,deliver_by) VALUES($1,$2::date,$3::date,NULLIF($4,'')::date)", w.GroupID, w.From, w.To, w.Deliver); err != nil {
				return personnelError(err)
			}
			added++
		}
		return nil
	})
	return added, err
}

// SaveSupplyWindow changes the dates of a window: its first day only while it has no requests.
func (s *Storage) SaveSupplyWindow(ctx context.Context, w models.SupplyWindow) error {
	return s.supplyScheduleTx(ctx, func(tx *sql.Tx) error {
		var from string
		var requests bool
		err := tx.QueryRowContext(ctx, `SELECT w.group_id,to_char(w.date_from,'YYYY-MM-DD'),COALESCE(to_char(w.nominal,'YYYY-MM-DD'),''),EXISTS(SELECT 1 FROM supply_requests r WHERE r.window_id=w.id)
 FROM supply_windows w WHERE w.id=$1`, w.ID).Scan(&w.GroupID, &from, &w.Nominal, &requests)
		if errors.Is(err, sql.ErrNoRows) {
			return storage.ErrNotFound
		}
		if err != nil {
			return err
		}
		free, err := supplyWindowFree(ctx, tx, w)
		if err != nil {
			return err
		}
		if !free || requests && from != w.From {
			return storage.ErrConflict
		}
		_, err = tx.ExecContext(ctx, "UPDATE supply_windows SET date_from=$2::date,date_to=$3::date,deliver_by=NULLIF($4,'')::date WHERE id=$1", w.ID, w.From, w.To, w.Deliver)
		return personnelError(err)
	})
}

// DeleteSupplyWindow removes a window with its unfilled requests; a filled one is a conflict. A day of the weekly
// schedule goes to the cancelled ones.
func (s *Storage) DeleteSupplyWindow(ctx context.Context, id int64) error {
	return s.supplyScheduleTx(ctx, func(tx *sql.Tx) error {
		var busy bool
		// The requests are locked first: a store sending one meanwhile is waited for.
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(bool_or(status>0),false) FROM (SELECT status FROM supply_requests WHERE window_id=$1 FOR UPDATE) x", id).Scan(&busy); err != nil {
			return err
		}
		if busy {
			return storage.ErrConflict
		}
		if _, err := tx.ExecContext(ctx, `UPDATE supply_groups g SET skipped=array_append(g.skipped,w.nominal) FROM supply_windows w
 WHERE w.id=$1 AND g.id=w.group_id AND g.weekly AND w.nominal IS NOT NULL AND NOT w.nominal=ANY(g.skipped)`, id); err != nil {
			return err
		}
		return affected(tx.ExecContext(ctx, "DELETE FROM supply_windows WHERE id=$1", id))
	})
}

func supplyMonday(d time.Time) time.Time { return d.AddDate(0, 0, -(int(d.Weekday())+6)%7) }

// EnsureSupplies makes the windows of the weekly groups till the day until (one a week, the cancelled days left out) and
// a new request for every store of the groups whose window is open today, once for a store and a window.
func (s *Storage) EnsureSupplies(ctx context.Context, today, now, until string) (int64, error) {
	var made int64
	err := s.supplyScheduleTx(ctx, func(tx *sql.Tx) error {
		first, err := time.Parse(time.DateOnly, today)
		if err != nil {
			return err
		}
		last, err := time.Parse(time.DateOnly, until)
		if err != nil {
			return err
		}
		type group struct {
			id              int64
			order, delivery int
			skipped         map[string]bool
			weeks           map[string]bool
			busy            [][2]string
		}
		groups := []*group{}
		rows, err := tx.QueryContext(ctx, `SELECT g.id,g.order_day,g.delivery_day,ARRAY(SELECT to_char(d,'YYYY-MM-DD') FROM unnest(g.skipped) d),
 COALESCE((SELECT json_agg(json_build_array(to_char(COALESCE(w.nominal,w.date_from),'YYYY-MM-DD'),to_char(w.date_from,'YYYY-MM-DD'),to_char(w.date_to,'YYYY-MM-DD')))
  FROM supply_windows w WHERE w.group_id=g.id AND w.date_to>=$1::date-31),'[]') FROM supply_groups g WHERE g.weekly`, today)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			g := &group{skipped: map[string]bool{}, weeks: map[string]bool{}}
			var skipped []string
			var windows []byte
			if err = rows.Scan(&g.id, &g.order, &g.delivery, pq.Array(&skipped), &windows); err != nil {
				return err
			}
			for _, d := range skipped {
				g.skipped[d] = true
			}
			var list [][3]string
			if err = json.Unmarshal(windows, &list); err != nil {
				return err
			}
			for _, w := range list {
				d, err := time.Parse(time.DateOnly, w[0])
				if err != nil {
					return err
				}
				g.weeks[supplyMonday(d).Format(time.DateOnly)] = true
				g.busy = append(g.busy, [2]string{w[1], w[2]})
			}
			groups = append(groups, g)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		rows.Close()
		for _, g := range groups {
			for d := supplyMonday(first).AddDate(0, 0, g.order-1); !d.After(last); d = d.AddDate(0, 0, 7) {
				v := d.Format(time.DateOnly)
				if d.Before(first) || g.skipped[v] || g.weeks[supplyMonday(d).Format(time.DateOnly)] ||
					slices.ContainsFunc(g.busy, func(b [2]string) bool { return b[0] <= v && v <= b[1] }) {
					continue
				}
				var deliver any
				if g.delivery > 0 {
					// The nearest such day of the week after the day of the order.
					n := (g.delivery - g.order + 7) % 7
					if n == 0 {
						n = 7
					}
					deliver = d.AddDate(0, 0, n).Format(time.DateOnly)
				}
				if _, err = tx.ExecContext(ctx, "INSERT INTO supply_windows(group_id,date_from,date_to,deliver_by,nominal) VALUES($1,$2::date,$2::date,$3::date,$2::date) ON CONFLICT DO NOTHING", g.id, v, deliver); err != nil {
					return err
				}
			}
		}
		result, err := tx.ExecContext(ctx, `WITH made AS (INSERT INTO supply_requests(window_id,store_id,opened_on)
 SELECT w.id,s.id,$1::date FROM supply_windows w JOIN stores s ON s.supply_group_id=w.group_id
 WHERE w.date_from<=$1::date AND w.date_to>=$1::date AND NOT `+closedStore("s")+` AND NOT EXISTS(SELECT 1 FROM supply_requests r WHERE r.window_id=w.id AND r.store_id=s.id)
 ORDER BY w.id,NULLIF(substring(s.name from '^[0-9]+'),'')::bigint NULLS LAST,s.name RETURNING id)
 INSERT INTO supply_history(request_id,at,text,author) SELECT id,$2::timestamp,'Открыта по графику','Система' FROM made ORDER BY id`, today, now)
		if err != nil {
			return err
		}
		made, err = result.RowsAffected()
		return err
	})
	return made, err
}

/* ---------- the requests ---------- */

// supplyGone ($1 — today): the store did not fill a weekly request before the next window opened, it waits no more.
const supplyGone = `(r.status=0 AND r.kind='' AND r.return_reason='' AND $1::date>COALESCE(r.extended,w.date_to) AND w.nominal IS NOT NULL
 AND EXISTS(SELECT 1 FROM supply_windows x WHERE x.group_id=w.group_id AND x.date_from>w.date_from AND x.date_from<=$1::date))`

func supplyDay(column string) string { return "COALESCE(to_char(" + column + ",'YYYY-MM-DD'),'')" }

var supplyRequestColumns = `r.id,r.store_id::text,s.name,COALESCE(s.supply_group_id,0),COALESCE(g.name,''),r.kind,r.status,` +
	supplyDay("COALESCE(w.date_from,r.date_from)") + "," + supplyDay("COALESCE(w.date_to,r.date_to)") + "," + supplyDay("CASE WHEN r.window_id IS NULL THEN r.deliver_by ELSE w.deliver_by END") + "," +
	supplyDay("r.extended") + ",r.return_reason,r.comment," + supplyDay("r.opened_on") + "," + supplyDay("r.submitted_on") + "," + supplyDay("r.picking_on") + "," +
	supplyDay("r.shipped_on") + "," + supplyDay("r.received_on") + `,r.picked_by,COALESCE(to_char(r.picked_at,'YYYY-MM-DD"T"HH24:MI:SS'),''),` + supplyGone + `,
 COALESCE(c.positions,0),COALESCE(c.fixed,0),COALESCE(c.short,0),COALESCE(c.pick_total,0),COALESCE(c.pick_done,0)`

const supplyRequestFrom = ` FROM supply_requests r JOIN stores s ON s.id=r.store_id LEFT JOIN supply_groups g ON g.id=s.supply_group_id LEFT JOIN supply_windows w ON w.id=r.window_id
 LEFT JOIN LATERAL (SELECT count(*) FILTER (WHERE i.ordered>0 OR i.to_ship>0) positions,
 count(*) FILTER (WHERE r.status>0 AND COALESCE(i.shipped,i.to_ship)<>i.ordered) fixed,
 count(*) FILTER (WHERE r.status=4 AND i.received<COALESCE(i.shipped,i.to_ship)) short,
 count(*) FILTER (WHERE i.picked OR COALESCE(i.shipped,i.to_ship)>0) pick_total,
 count(*) FILTER (WHERE i.picked) pick_done FROM supply_request_items i WHERE i.request_id=r.id) c ON TRUE`

func supplyRequests(ctx context.Context, q supplyQuerier, today, where string, args ...any) ([]models.SupplyRequest, error) {
	rows, err := q.QueryContext(ctx, "SELECT "+supplyRequestColumns+supplyRequestFrom+" WHERE "+where, append([]any{today}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.SupplyRequest{}
	for rows.Next() {
		var v models.SupplyRequest
		if err = rows.Scan(&v.ID, &v.StoreID, &v.Store, &v.GroupID, &v.Group, &v.Kind, &v.Status, &v.From, &v.To, &v.Deliver, &v.Extended, &v.Reason, &v.Comment,
			&v.Dates[0], &v.Dates[1], &v.Dates[2], &v.Dates[3], &v.Dates[4], &v.PickedBy, &v.PickedAt, &v.Gone, &v.Positions, &v.Fixed, &v.Short, &v.PickTotal, &v.PickDone); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// supplyLines puts the lines into the requests.
func supplyLines(ctx context.Context, q supplyQuerier, list []models.SupplyRequest) error {
	if len(list) == 0 {
		return nil
	}
	ids, index := make([]int64, len(list)), map[int64]int{}
	for i := range list {
		list[i].Lines = []models.SupplyLine{}
		ids[i], index[list[i].ID] = list[i].ID, i
	}
	rows, err := q.QueryContext(ctx, "SELECT request_id,item_id,ordered,to_ship,shipped,received,picked,needed,rest FROM supply_request_items WHERE request_id=ANY($1) ORDER BY request_id,item_id", pq.Array(ids))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var v models.SupplyLine
		if err = rows.Scan(&id, &v.ItemID, &v.Ordered, &v.ToShip, &v.Shipped, &v.Received, &v.Picked, &v.Needed, &v.Rest); err != nil {
			return err
		}
		r := &list[index[id]]
		r.Lines = append(r.Lines, v)
	}
	return rows.Err()
}

// SupplyRequests reads the requests of the filter, the later windows first.
func (s *Storage) SupplyRequests(ctx context.Context, f models.SupplyFilter, today string) ([]models.SupplyRequest, error) {
	where, args := "$1::date IS NOT NULL", []any{}
	switch {
	case f.IDs != nil:
		where, args = "r.id=ANY($2)", []any{pq.Array(f.IDs)}
	case f.StoreID != "":
		where, args = "r.store_id=$2::uuid AND (r.status<4 AND NOT "+supplyGone+" OR r.received_on>=$3::date)", []any{f.StoreID, f.Since}
	case f.Queue:
		where = "(r.status IN (1,2) OR r.status=3 AND r.picked_by<>'' AND r.shipped_on=$1::date)"
	case f.Month != "all":
		where, args = "(to_char(COALESCE(w.date_from,r.date_from),'YYYY-MM')=$2 OR r.status<4 AND NOT "+supplyGone+")", []any{f.Month}
	}
	out, err := supplyRequests(ctx, s.db, today, where+" ORDER BY COALESCE(w.date_from,r.date_from) DESC,r.id", args...)
	if err != nil {
		return nil, err
	}
	if f.Lines {
		if err = supplyLines(ctx, s.db, out); err != nil {
			return nil, err
		}
	}
	if f.History {
		for i := range out {
			if out[i].History, err = s.supplyHistory(ctx, out[i].ID); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func (s *Storage) supplyHistory(ctx context.Context, id int64) ([]models.SupplyHistory, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT to_char(at,'YYYY-MM-DD"T"HH24:MI:SS'),text,author FROM supply_history WHERE request_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.SupplyHistory{}
	for rows.Next() {
		var v models.SupplyHistory
		if err = rows.Scan(&v.At, &v.Text, &v.Author); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SupplyFirstDay is the day of the first request ("" — there are none).
func (s *Storage) SupplyFirstDay(ctx context.Context) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT COALESCE(to_char(min(COALESCE(w.date_from,r.date_from)),'YYYY-MM-DD'),'') FROM supply_requests r LEFT JOIN supply_windows w ON w.id=r.window_id").Scan(&v)
	return v, err
}

// SupplyPrevious is what the store ordered in its last filled request of a window before the day (nil — none).
func (s *Storage) SupplyPrevious(ctx context.Context, store, before string) (*models.SupplyPrevious, error) {
	v := models.SupplyPrevious{Items: map[int64]int{}}
	err := s.db.QueryRowContext(ctx, `SELECT r.id FROM supply_requests r LEFT JOIN supply_windows w ON w.id=r.window_id WHERE r.store_id=$1::uuid AND r.status>0 AND COALESCE(w.date_from,r.date_from)<$2::date
 ORDER BY COALESCE(w.date_from,r.date_from) DESC,r.id DESC LIMIT 1`, store, before).Scan(&v.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT item_id,ordered FROM supply_request_items WHERE request_id=$1 AND ordered>0", v.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item int64
		var n int
		if err = rows.Scan(&item, &n); err != nil {
			return nil, err
		}
		v.Items[item] = n
	}
	return &v, rows.Err()
}

func addSupplyLines(ctx context.Context, tx *sql.Tx, r models.SupplyRequest) error {
	for _, l := range r.Lines {
		if l.Ordered == 0 && l.ToShip == 0 && l.Rest == nil && !l.Picked && (l.Shipped == nil || *l.Shipped == 0) {
			continue
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO supply_request_items(request_id,item_id,ordered,to_ship,shipped,received,picked,needed,rest) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)",
			r.ID, l.ItemID, l.Ordered, l.ToShip, l.Shipped, l.Received, l.Picked, l.Needed, l.Rest); err != nil {
			return personnelError(err)
		}
	}
	return nil
}
func addSupplyHistory(ctx context.Context, tx *sql.Tx, r models.SupplyRequest) error {
	for _, h := range r.History {
		if _, err := tx.ExecContext(ctx, "INSERT INTO supply_history(request_id,at,text,author,user_id) VALUES($1,$2::timestamp,$3,$4,NULLIF($5::bigint,0))", r.ID, h.At, h.Text, h.Author, h.UserID); err != nil {
			return personnelError(err)
		}
	}
	return nil
}

// AddSupplyRequest adds a request out of the schedule with its lines and history.
func (s *Storage) AddSupplyRequest(ctx context.Context, r models.SupplyRequest) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err = tx.QueryRowContext(ctx, `INSERT INTO supply_requests(store_id,kind,date_from,date_to,deliver_by,opened_on) VALUES($1::uuid,$2,$3::date,$4::date,NULLIF($5,'')::date,$6::date) RETURNING id`,
		r.StoreID, r.Kind, r.From, r.To, r.Deliver, r.Dates[0]).Scan(&r.ID); err != nil {
		return 0, personnelError(err)
	}
	if err = addSupplyLines(ctx, tx, r); err != nil {
		return 0, err
	}
	if err = addSupplyHistory(ctx, tx, r); err != nil {
		return 0, err
	}
	return r.ID, personnelError(tx.Commit())
}

// UpdateSupplyRequests changes the requests by the rule in one transaction (all or none): each is read under a lock with
// its lines, the rule changes it and adds to its history (empty before the rule).
func (s *Storage) UpdateSupplyRequests(ctx context.Context, ids []int64, today string, change func(*models.SupplyRequest, models.SupplyCatalog) error) error {
	ids = slices.Clone(ids)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	ids = slices.Compact(ids)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var found int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM (SELECT id FROM supply_requests WHERE id=ANY($1) ORDER BY id FOR UPDATE) x", pq.Array(ids)).Scan(&found); err != nil {
		return err
	}
	if found != len(ids) {
		return storage.ErrNotFound
	}
	catalog, err := supplyCatalog(ctx, tx)
	if err != nil {
		return err
	}
	list, err := supplyRequests(ctx, tx, today, "r.id=ANY($2) ORDER BY r.id", pq.Array(ids))
	if err != nil {
		return err
	}
	if err = supplyLines(ctx, tx, list); err != nil {
		return err
	}
	for _, r := range list {
		if err = change(&r, catalog); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE supply_requests SET status=$2,extended=NULLIF($3,'')::date,return_reason=$4,comment=$5,opened_on=COALESCE(NULLIF($6,'')::date,opened_on),
 submitted_on=NULLIF($7,'')::date,picking_on=NULLIF($8,'')::date,shipped_on=NULLIF($9,'')::date,received_on=NULLIF($10,'')::date,picked_by=$11,picked_at=NULLIF($12,'')::timestamp WHERE id=$1`,
			r.ID, r.Status, r.Extended, r.Reason, r.Comment, r.Dates[0], r.Dates[1], r.Dates[2], r.Dates[3], r.Dates[4], r.PickedBy, r.PickedAt); err != nil {
			return personnelError(err)
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM supply_request_items WHERE request_id=$1", r.ID); err != nil {
			return err
		}
		if err = addSupplyLines(ctx, tx, r); err != nil {
			return err
		}
		if err = addSupplyHistory(ctx, tx, r); err != nil {
			return err
		}
	}
	return personnelError(tx.Commit())
}

// DeleteSupplyRequest removes a new request out of the schedule.
func (s *Storage) DeleteSupplyRequest(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM supply_requests WHERE id=$1 AND kind<>'' AND status=0", id)
	if err != nil {
		return personnelError(err)
	}
	if n, err := result.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return storage.ErrConflict
}
