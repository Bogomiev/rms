package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"
	"rms/internal/domain/models"
	"rms/internal/storage"
)

// salesNow is the wall clock of the scheduler timezone ($tz is its name), like the markdowns.
func salesNow(tz string) string { return "(CURRENT_TIMESTAMP AT TIME ZONE " + tz + ")" }

const salesPlanUploadColumns = `u.id,u.year,u.month,u.kind,u.file,COALESCE(u.store_id::text,''),COALESCE(s.name,''),u.old_amount,u.new_amount,
 u.stores,u.amount,COALESCE(us.name,''),to_char(u.at,'YYYY-MM-DD"T"HH24:MI:SS'),
 u.kind='file' AND u.id=(SELECT max(id) FROM sales_plan_uploads a WHERE a.year=u.year AND a.month=u.month AND a.kind='file'),
 u.reason,u.kind='file' AND u.at>=make_date(u.year,u.month,1)+interval '1 month'`
const salesPlanUploadFrom = ` FROM sales_plan_uploads u LEFT JOIN stores s ON s.id=u.store_id LEFT JOIN users us ON us.id=u.user_id`

func scanSalesPlanUpload(row interface{ Scan(...any) error }) (models.SalesPlanUpload, error) {
	var v models.SalesPlanUpload
	var old, nw sql.NullInt64
	err := row.Scan(&v.ID, &v.Year, &v.Month, &v.Kind, &v.File, &v.StoreID, &v.StoreName, &old, &nw, &v.Stores, &v.Amount, &v.User, &v.At, &v.Active, &v.Reason, &v.Retro)
	v.OldAmount, v.NewAmount = nullInt(old), nullInt(nw)
	return v, err
}
func nullInt(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

// SalesPlanYear reads the table of a year: all stores (by their number), the file upload in force of each month and
// the plans of the year.
func (s *Storage) SalesPlanYear(ctx context.Context, year int, tz string) (models.SalesPlanYear, error) {
	out := models.SalesPlanYear{Year: year, Stores: []models.SalesPlanStore{}, Months: make([]*models.SalesPlanUpload, 12), Plans: []models.SalesPlan{}}
	if err := s.db.QueryRowContext(ctx, "SELECT to_char("+salesNow("$1")+",'YYYY-MM-DD')", tz).Scan(&out.Current); err != nil {
		return out, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id::text,code,name FROM stores s WHERE NOT `+closedStore("s")+` ORDER BY NULLIF(substring(name from '^[0-9]+'),'')::bigint NULLS LAST,name`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var v models.SalesPlanStore
		if err = rows.Scan(&v.ID, &v.Code, &v.Name); err != nil {
			rows.Close()
			return out, err
		}
		out.Stores = append(out.Stores, v)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows, err = s.db.QueryContext(ctx, "SELECT "+salesPlanUploadColumns+salesPlanUploadFrom+
		` WHERE u.id IN (SELECT max(id) FROM sales_plan_uploads WHERE year=$1 AND kind='file' GROUP BY month)`, year)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		v, err := scanSalesPlanUpload(rows)
		if err != nil {
			rows.Close()
			return out, err
		}
		out.Months[v.Month-1] = &v
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT p.store_id::text,p.month,p.amount,p.file_amount,COALESCE(u.name,''),COALESCE(to_char(p.edited_at,'YYYY-MM-DD"T"HH24:MI:SS'),''),p.periods,COALESCE(d.method,'')
 FROM sales_plans p LEFT JOIN users u ON u.id=p.edited_by LEFT JOIN sales_plan_days d ON d.year=p.year AND d.month=p.month AND d.store_id=p.store_id
 WHERE p.year=$1 AND p.store_id NOT IN `+closedStoreIDs+` ORDER BY p.month,p.store_id`, year)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var v models.SalesPlan
		var amount, file sql.NullInt64
		var periods []byte
		if err = rows.Scan(&v.StoreID, &v.Month, &amount, &file, &v.EditedBy, &v.EditedAt, &periods, &v.DayMethod); err != nil {
			return out, err
		}
		if err = json.Unmarshal(periods, &v.Periods); err != nil {
			return out, err
		}
		v.Amount, v.FileAmount = nullInt(amount), nullInt(file)
		out.Plans = append(out.Plans, v)
	}
	return out, rows.Err()
}

// SalesPlanLog lists the uploads and edits of a year, the latest first.
func (s *Storage) SalesPlanLog(ctx context.Context, year int) ([]models.SalesPlanUpload, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+salesPlanUploadColumns+salesPlanUploadFrom+" WHERE u.year=$1 ORDER BY u.id DESC", year)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.SalesPlanUpload{}
	for rows.Next() {
		v, err := scanSalesPlanUpload(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ImportSalesPlan replaces the plan of a month with the rows of a file (the stores are unique and known: an unknown
// store is not found) and records the upload. A closed month takes the confirmation (otherwise a conflict). The split
// of the month by day stays and follows the new plans.
func (s *Storage) ImportSalesPlan(ctx context.Context, in models.SalesPlanImport, user int64, tz string) (int64, error) {
	stores, amounts, periods := make([]string, len(in.Rows)), make([]int64, len(in.Rows)), make([]string, len(in.Rows))
	var total int64
	for i, r := range in.Rows {
		stores[i], amounts[i] = r.StoreID, r.Amount
		total += r.Amount
		p := r.Periods
		if p == nil {
			p = []models.SalesPlanPeriod{}
		}
		v, err := json.Marshal(p)
		if err != nil {
			return 0, err
		}
		periods[i] = string(v)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(714206917, $1)", in.Year*100+in.Month); err != nil {
		return 0, err
	}
	closed, err := monthClosed(ctx, tx, in.Year, in.Month, tz)
	if err != nil {
		return 0, err
	}
	if closed && !in.ConfirmPast {
		return 0, storage.ErrConflict
	}
	var known int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM stores WHERE id=ANY($1::uuid[])", pq.Array(stores)).Scan(&known); err != nil {
		return 0, personnelError(err)
	}
	if known != len(stores) {
		return 0, storage.ErrNotFound
	}
	var id int64
	if err = tx.QueryRowContext(ctx, `INSERT INTO sales_plan_uploads(year,month,kind,file,reason,stores,amount,user_id,at) VALUES($1,$2,'file',$3,$8,$4,$5,$6,`+salesNow("$7")+`) RETURNING id`,
		in.Year, in.Month, in.File, len(in.Rows), total, user, tz, in.Reason).Scan(&id); err != nil {
		return 0, personnelError(err)
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sales_plans WHERE year=$1 AND month=$2", in.Year, in.Month); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO sales_plans(year,month,store_id,amount,file_amount,periods)
 SELECT $1,$2,v.store,v.amount,v.amount,v.periods FROM unnest($3::uuid[],$4::bigint[],$5::jsonb[]) AS v(store,amount,periods)`,
		in.Year, in.Month, pq.Array(stores), pq.Array(amounts), pq.Array(periods)); err != nil {
		return 0, personnelError(err)
	}
	return id, personnelError(tx.Commit())
}

// EditSalesPlan corrects the plan of a store for a month that has a file upload and is not closed (otherwise a
// conflict) and records the edit; a plan back to the file amount is no longer marked edited. It returns the plan
// before the edit.
func (s *Storage) EditSalesPlan(ctx context.Context, in models.SalesPlanEdit, user int64, tz string) (*int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Uploads and edits of the same month wait for each other.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(714206917, $1)", in.Year*100+in.Month); err != nil {
		return nil, err
	}
	var loaded bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sales_plan_uploads WHERE year=$1 AND month=$2 AND kind='file')", in.Year, in.Month).Scan(&loaded); err != nil {
		return nil, err
	}
	closed, err := monthClosed(ctx, tx, in.Year, in.Month, tz)
	if err != nil {
		return nil, err
	}
	if !loaded || closed {
		return nil, storage.ErrConflict
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM stores WHERE id=$1::uuid)", in.StoreID).Scan(&exists); err != nil {
		return nil, personnelError(err)
	}
	if !exists {
		return nil, storage.ErrNotFound
	}
	var old, file sql.NullInt64
	err = tx.QueryRowContext(ctx, "SELECT amount,file_amount FROM sales_plans WHERE year=$1 AND month=$2 AND store_id=$3::uuid FOR UPDATE", in.Year, in.Month, in.StoreID).Scan(&old, &file)
	found := err == nil
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	before := nullInt(old)
	if sameAmount(before, in.Amount) {
		return before, nil
	}
	switch {
	case !found:
		// A store that was not in the file.
		_, err = tx.ExecContext(ctx, "INSERT INTO sales_plans(year,month,store_id,amount,edited_by,edited_at) VALUES($1,$2,$3::uuid,$4::bigint,$5::bigint,"+salesNow("$6")+")",
			in.Year, in.Month, in.StoreID, in.Amount, user, tz)
	case in.Amount == nil && !file.Valid:
		_, err = tx.ExecContext(ctx, "DELETE FROM sales_plans WHERE year=$1 AND month=$2 AND store_id=$3::uuid", in.Year, in.Month, in.StoreID)
	case sameAmount(nullInt(file), in.Amount):
		// Back to the amount of the file: no longer edited.
		_, err = tx.ExecContext(ctx, "UPDATE sales_plans SET amount=file_amount,edited_by=NULL,edited_at=NULL WHERE year=$1 AND month=$2 AND store_id=$3::uuid", in.Year, in.Month, in.StoreID)
	default:
		_, err = tx.ExecContext(ctx, "UPDATE sales_plans SET amount=$4::bigint,edited_by=$5::bigint,edited_at="+salesNow("$6")+" WHERE year=$1 AND month=$2 AND store_id=$3::uuid",
			in.Year, in.Month, in.StoreID, in.Amount, user, tz)
	}
	if err != nil {
		return nil, personnelError(err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO sales_plan_uploads(year,month,kind,store_id,old_amount,new_amount,stores,amount,user_id,at)
 VALUES($1,$2,'edit',$3::uuid,$4::bigint,$5::bigint,1,COALESCE($5::bigint,0),$6,`+salesNow("$7")+`)`, in.Year, in.Month, in.StoreID, before, in.Amount, user, tz); err != nil {
		return nil, personnelError(err)
	}
	return before, personnelError(tx.Commit())
}
func sameAmount(a, b *int64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// DayPlan is the plan of a day from the plan of its month in force: the share of the period of the day (its part of
// the periods of the file) spread evenly over the days of the period, or the plan of the month divided by its days
// when the file had no periods or they do not cover the day.
func DayPlan(amount int64, periods []models.SalesPlanPeriod, day time.Time) float64 {
	days := time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	var total int64
	for _, p := range periods {
		total += p.Amount
	}
	if total > 0 {
		for _, p := range periods {
			if day.Day() >= p.From && day.Day() <= p.To {
				return float64(amount) * float64(p.Amount) / float64(total) / float64(p.To-p.From+1)
			}
		}
	}
	return float64(amount) / float64(days)
}

// ecomSale keeps the cancelled orders out of the e-com sales.
const ecomSale = `COALESCE(status,'') NOT ILIKE '%отмен%' AND COALESCE(status,'') NOT ILIKE '%cancel%'`

// SalesPlanDays reads the stats of a month by day for the table of plans: for every store with a plan in force or
// sales in the month, the plan of each day (as in the dashboard widget) and the sales of each day by channel.
func (s *Storage) SalesPlanDays(ctx context.Context, year, month int, tz string) (models.SalesPlanDays, error) {
	return s.salesPlanDays(ctx, year, month, tz, "")
}

// StoreDaysSales reads the plan and the sales of each day of the current month (the time of the stores) of a store.
func (s *Storage) StoreDaysSales(ctx context.Context, store, tz string) (models.StoreDaysSales, error) {
	out := models.StoreDaysSales{StoreID: store}
	var exists bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM stores WHERE id=$1::uuid)", store).Scan(&exists); err != nil {
		return out, err
	}
	if !exists {
		return out, storage.ErrNotFound
	}
	var now time.Time
	if err := s.db.QueryRowContext(ctx, "SELECT "+salesNow("$1"), tz).Scan(&now); err != nil {
		return out, err
	}
	v, err := s.salesPlanDays(ctx, now.Year(), int(now.Month()), tz, store)
	if err != nil {
		return out, err
	}
	out.Year, out.Month, out.Days, out.Current = v.Year, v.Month, v.Days, v.Current
	out.Retail, out.Ecom = make([]float64, v.Days), make([]float64, v.Days)
	if len(v.Stores) == 1 {
		out.Plan, out.Retail, out.Ecom = v.Stores[0].Plan, v.Stores[0].Retail, v.Stores[0].Ecom
	}
	return out, nil
}

// salesPlanDays is SalesPlanDays of all the stores, or of the one given.
func (s *Storage) salesPlanDays(ctx context.Context, year, month int, tz, store string) (models.SalesPlanDays, error) {
	only, args := "", []any{}
	if store != "" {
		only, args = " AND store_id=$3::uuid", []any{store}
	}
	first := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	days := first.AddDate(0, 1, -1).Day()
	out := models.SalesPlanDays{Year: year, Month: month, Days: days, Stores: []models.SalesPlanDayStore{}}
	if err := s.db.QueryRowContext(ctx, "SELECT to_char("+salesNow("$1")+",'YYYY-MM-DD')", tz).Scan(&out.Current); err != nil {
		return out, err
	}
	stores := map[string]*models.SalesPlanDayStore{}
	get := func(id string) *models.SalesPlanDayStore {
		if v, ok := stores[id]; ok {
			return v
		}
		v := &models.SalesPlanDayStore{StoreID: id, Retail: make([]float64, days), Ecom: make([]float64, days)}
		stores[id] = v
		return v
	}
	rows, err := s.db.QueryContext(ctx, `SELECT p.store_id::text,p.amount,p.periods,d.weights,COALESCE(d.method,'') FROM sales_plans p
 LEFT JOIN sales_plan_days d ON d.year=p.year AND d.month=p.month AND d.store_id=p.store_id
 WHERE p.year=$1 AND p.month=$2 AND p.amount IS NOT NULL AND p.store_id NOT IN `+closedStoreIDs+strings.ReplaceAll(only, "store_id", "p.store_id"), append([]any{year, month}, args...)...)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var id, method string
		var amount int64
		var rawPeriods, rawWeights []byte
		var periods []models.SalesPlanPeriod
		var weights []float64
		if err = rows.Scan(&id, &amount, &rawPeriods, &rawWeights, &method); err == nil {
			periods, weights, err = planParts(rawPeriods, rawWeights)
		}
		if err != nil {
			rows.Close()
			return out, err
		}
		v := get(id)
		v.Method = method
		v.Plan = MonthPlan(amount, periods, weights, year, month)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return out, err
	}
	from, to := first.Format(time.DateOnly), first.AddDate(0, 1, 0).Format(time.DateOnly)
	for _, q := range []struct {
		sql    string
		retail bool
	}{
		{`SELECT store_id::text,extract(day FROM date)::int,sum(amount)::float8 FROM receipts
 WHERE date>=$1::date AND date<$2::date AND store_id IS NOT NULL AND store_id NOT IN ` + closedStoreIDs + only + ` GROUP BY 1,2`, true},
		{`SELECT store_id::text,extract(day FROM delivery_date)::int,sum(amount)::float8 FROM ecom_orders
 WHERE delivery_date>=$1::date AND delivery_date<$2::date AND store_id IS NOT NULL AND store_id NOT IN ` + closedStoreIDs + only + ` AND ` + ecomSale + ` GROUP BY 1,2`, false},
	} {
		rows, err := s.db.QueryContext(ctx, q.sql, append([]any{from, to}, args...)...)
		if err != nil {
			return out, err
		}
		for rows.Next() {
			var id string
			var day int
			var sum float64
			if err = rows.Scan(&id, &day, &sum); err != nil {
				rows.Close()
				return out, err
			}
			if day < 1 || day > days {
				continue
			}
			if v := get(id); q.retail {
				v.Retail[day-1] = sum
			} else {
				v.Ecom[day-1] = sum
			}
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return out, err
		}
	}
	for _, v := range stores {
		out.Stores = append(out.Stores, *v)
	}
	sort.Slice(out.Stores, func(i, j int) bool { return out.Stores[i].StoreID < out.Stores[j].StoreID })
	return out, nil
}

// salesChannel reads a channel of a day; the query takes the store ($1) and the day ($2).
func (s *Storage) salesChannel(ctx context.Context, query string, store string, day string) (models.SalesChannel, error) {
	var v models.SalesChannel
	err := s.db.QueryRowContext(ctx, query, store, day).Scan(&v.Sum, &v.Count, &v.Lines)
	return v, err
}

// StoreSales reads the dashboard widget of a store: the sales of today and yesterday by channel against the plan
// of the day, whether yesterday's retail sales report is in, the time of the last receipt and the usual pace.
// Retail: the receipts of the day (their lines are number_items). E-com: the orders delivered on the day, cancelled
// ones aside (their lines are number_items too).
func (s *Storage) StoreSales(ctx context.Context, store string, tz string) (models.StoreSales, error) {
	var out models.StoreSales
	var now time.Time
	if err := s.db.QueryRowContext(ctx, "SELECT "+salesNow("$1"), tz).Scan(&now); err != nil {
		return out, err
	}
	var exists bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM stores WHERE id=$1::uuid)", store).Scan(&exists); err != nil {
		return out, personnelError(err)
	}
	if !exists {
		return out, storage.ErrNotFound
	}
	out.Now = now.Format("15:04")
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for i, day := range []time.Time{today, today.AddDate(0, 0, -1)} {
		d := models.StoreSalesDay{Date: day.Format(time.DateOnly)}
		var err error
		if d.Retail, err = s.salesChannel(ctx, `SELECT COALESCE(sum(amount),0)::float8,count(*),COALESCE(sum(number_items),0)
 FROM receipts WHERE store_id=$1::uuid AND date>=$2::date AND date<$2::date+1`, store, d.Date); err != nil {
			return out, err
		}
		if d.Ecom, err = s.salesChannel(ctx, `SELECT COALESCE(sum(amount),0)::float8,count(*),COALESCE(sum(number_items),0)
 FROM ecom_orders WHERE store_id=$1::uuid AND delivery_date=$2::date AND `+ecomSale, store, d.Date); err != nil {
			return out, err
		}
		var plan sql.NullInt64
		var rawPeriods, rawWeights []byte
		if err = s.db.QueryRowContext(ctx, `SELECT p.amount,p.periods,d.weights FROM sales_plans p
 LEFT JOIN sales_plan_days d ON d.year=p.year AND d.month=p.month AND d.store_id=p.store_id
 WHERE p.year=$1 AND p.month=$2 AND p.store_id=$3::uuid`, day.Year(), int(day.Month()), store).Scan(&plan, &rawPeriods, &rawWeights); err != nil && err != sql.ErrNoRows {
			return out, err
		}
		if plan.Valid {
			periods, weights, err := planParts(rawPeriods, rawWeights)
			if err != nil {
				return out, err
			}
			v := MonthPlan(plan.Int64, periods, weights, day.Year(), int(day.Month()))[day.Day()-1]
			d.Plan = &v
		}
		if i == 0 {
			out.Today = d
			continue
		}
		var report bool
		if err = s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM retail_sales_reports WHERE store_id=$1::uuid AND COALESCE(shift_date,date::date)=$2::date)", store, d.Date).Scan(&report); err != nil {
			return out, err
		}
		d.Report = &report
		out.Yesterday = d
	}
	var last sql.NullString
	if err := s.db.QueryRowContext(ctx, "SELECT to_char(max(date),'HH24:MI') FROM receipts WHERE store_id=$1::uuid AND date>=$2::date AND date<$2::date+1", store, out.Today.Date).Scan(&last); err != nil {
		return out, err
	}
	out.LastReceipt = last.String
	// The usual pace: of the retail sales of the last four weeks (at least three days with sales), the share made
	// by this time of the day.
	var pace sql.NullFloat64
	if err := s.db.QueryRowContext(ctx, `WITH d AS (SELECT date::date AS day,sum(amount) AS total,COALESCE(sum(amount) FILTER (WHERE date::time<=$3::time),0) AS part
 FROM receipts WHERE store_id=$1::uuid AND date>=$2::date-28 AND date<$2::date GROUP BY 1 HAVING sum(amount)>0)
 SELECT CASE WHEN count(*)>=3 THEN (sum(part)/sum(total))::float8 END FROM d`, store, out.Today.Date, now.Format("15:04:05")).Scan(&pace); err != nil {
		return out, err
	}
	if pace.Valid {
		v := pace.Float64
		out.Pace = &v
	}
	return out, nil
}
