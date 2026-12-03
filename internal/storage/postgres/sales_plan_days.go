package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"time"

	"github.com/lib/pq"
	"rms/internal/domain/models"
	"rms/internal/storage"
)

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// monthClosed tells whether a month is over by the clock of the scheduler: the plan of a closed month is not edited,
// formed or split by day, and an upload for it is confirmed separately.
func monthClosed(ctx context.Context, q rowQuerier, year, month int, tz string) (bool, error) {
	var closed bool
	err := q.QueryRowContext(ctx, "SELECT make_date($1,$2,1) < date_trunc('month',"+salesNow("$3")+")::date", year, month, tz).Scan(&closed)
	return closed, err
}

// SplitPlan spreads a plan over the days by their coefficients in whole rubles: each day gets its share rounded down
// and the rest goes to the day with the largest coefficient, so the days add up to the plan. No coefficients above
// zero give zeros.
func SplitPlan(amount int64, weights []float64) []int64 {
	out := make([]int64, len(weights))
	var sum float64
	top := 0
	for i, w := range weights {
		sum += w
		if w > weights[top] {
			top = i
		}
	}
	if sum <= 0 {
		return out
	}
	var given int64
	for i, w := range weights {
		out[i] = int64(math.Floor(float64(amount) * w / sum))
		given += out[i]
	}
	out[top] += amount - given
	return out
}

// MonthPlan is the plan of each day of a month (day 1 first) from the plan of the month in force: by the coefficients
// of its split by day when they cover the month, otherwise by the periods of the file or evenly (DayPlan).
func MonthPlan(amount int64, periods []models.SalesPlanPeriod, weights []float64, year, month int) []float64 {
	first := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	days := first.AddDate(0, 1, -1).Day()
	out := make([]float64, days)
	var sum float64
	for _, w := range weights {
		sum += w
	}
	if len(weights) == days && sum > 0 {
		for i, v := range SplitPlan(amount, weights) {
			out[i] = float64(v)
		}
		return out
	}
	for d := range days {
		out[d] = DayPlan(amount, periods, first.AddDate(0, 0, d))
	}
	return out
}

// planParts reads the periods of the file and the coefficients of the split by day of a plan (JSONB; NULL: none).
func planParts(periods, weights []byte) ([]models.SalesPlanPeriod, []float64, error) {
	var p []models.SalesPlanPeriod
	var w []float64
	if len(periods) > 0 {
		if err := json.Unmarshal(periods, &p); err != nil {
			return nil, nil, err
		}
	}
	if len(weights) > 0 {
		if err := json.Unmarshal(weights, &w); err != nil {
			return nil, nil, err
		}
	}
	return p, w, nil
}

// weekWeights are the coefficients of the days of a month from the coefficients of Monday..Sunday.
func weekWeights(week []float64, year, month int) []float64 {
	first := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	out := make([]float64, first.AddDate(0, 1, -1).Day())
	for d := range out {
		out[d] = week[(int(first.AddDate(0, 0, d).Weekday())+6)%7]
	}
	return out
}

// SplitSalesPlan saves how the plans of stores for a month are spread over its days (a split replaces the one
// before). A closed month is a conflict; a store without a plan in force for the month is not found.
func (s *Storage) SplitSalesPlan(ctx context.Context, in models.SalesPlanSplit, user int64, tz string) error {
	stores, weights := make([]string, len(in.Stores)), make([]string, len(in.Stores))
	for i, r := range in.Stores {
		b, err := json.Marshal(r.Weights)
		if err != nil {
			return err
		}
		stores[i], weights[i] = r.StoreID, string(b)
	}
	var week any
	if in.Week != nil {
		b, err := json.Marshal(in.Week)
		if err != nil {
			return err
		}
		week = string(b)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(714206917, $1)", in.Year*100+in.Month); err != nil {
		return err
	}
	closed, err := monthClosed(ctx, tx, in.Year, in.Month, tz)
	if err != nil {
		return err
	}
	if closed {
		return storage.ErrConflict
	}
	var planned int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM sales_plans WHERE year=$1 AND month=$2 AND amount IS NOT NULL AND store_id=ANY($3::uuid[])",
		in.Year, in.Month, pq.Array(stores)).Scan(&planned); err != nil {
		return personnelError(err)
	}
	if planned != len(stores) {
		return storage.ErrNotFound
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO sales_plan_days(year,month,store_id,method,weights,week,user_id,at)
 SELECT $1,$2,v.store,$4,v.weights,$5::jsonb,$6,`+salesNow("$7")+` FROM unnest($3::uuid[],$8::jsonb[]) AS v(store,weights)
 ON CONFLICT (year,month,store_id) DO UPDATE SET method=EXCLUDED.method,weights=EXCLUDED.weights,week=EXCLUDED.week,user_id=EXCLUDED.user_id,at=EXCLUDED.at`,
		in.Year, in.Month, pq.Array(stores), in.Method, week, user, tz, pq.Array(weights)); err != nil {
		return personnelError(err)
	}
	return personnelError(tx.Commit())
}

// GenerateSalesPlan forms the plan of a month from the plan in force of another month (see SalesPlanGenerate) and
// records it as an upload of the month. It returns the upload and how many stores got a plan. A closed month is a
// conflict; no plan to form from is not found.
func (s *Storage) GenerateSalesPlan(ctx context.Context, in models.SalesPlanGenerate, user int64, tz string) (int64, int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(714206917, $1)", in.Year*100+in.Month); err != nil {
		return 0, 0, err
	}
	closed, err := monthClosed(ctx, tx, in.Year, in.Month, tz)
	if err != nil {
		return 0, 0, err
	}
	if closed {
		return 0, 0, storage.ErrConflict
	}
	rows, err := tx.QueryContext(ctx, `SELECT store_id::text,amount FROM sales_plans WHERE year=$1 AND month=$2 AND amount IS NOT NULL
 AND (cardinality($3::uuid[])=0 OR store_id=ANY($3::uuid[])) AND store_id NOT IN `+closedStoreIDs+` ORDER BY store_id`, in.BaseYear, in.BaseMonth, pq.Array(in.Stores))
	if err != nil {
		return 0, 0, personnelError(err)
	}
	var stores []string
	var amounts []int64
	for rows.Next() {
		var id string
		var base int64
		if err = rows.Scan(&id, &base); err != nil {
			rows.Close()
			return 0, 0, err
		}
		k := in.K
		if o, ok := in.Overrides[id]; ok {
			k = o
		}
		if v := int64(math.Round(float64(base)*k/1000)) * 1000; v > 0 {
			stores, amounts = append(stores, id), append(amounts, v)
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return 0, 0, err
	}
	if len(stores) == 0 {
		return 0, 0, storage.ErrNotFound
	}
	// All the stores replace the month as a whole; chosen stores replace their own plans only.
	if len(in.Stores) == 0 {
		_, err = tx.ExecContext(ctx, "DELETE FROM sales_plans WHERE year=$1 AND month=$2", in.Year, in.Month)
	} else {
		_, err = tx.ExecContext(ctx, "DELETE FROM sales_plans WHERE year=$1 AND month=$2 AND store_id=ANY($3::uuid[])", in.Year, in.Month, pq.Array(stores))
	}
	if err != nil {
		return 0, 0, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO sales_plans(year,month,store_id,amount,file_amount)
 SELECT $1,$2,v.store,v.amount,v.amount FROM unnest($3::uuid[],$4::bigint[]) AS v(store,amount)`, in.Year, in.Month, pq.Array(stores), pq.Array(amounts)); err != nil {
		return 0, 0, personnelError(err)
	}
	var count int
	var total int64
	if err = tx.QueryRowContext(ctx, "SELECT count(*),COALESCE(sum(amount),0) FROM sales_plans WHERE year=$1 AND month=$2 AND amount IS NOT NULL", in.Year, in.Month).Scan(&count, &total); err != nil {
		return 0, 0, err
	}
	var id int64
	if err = tx.QueryRowContext(ctx, `INSERT INTO sales_plan_uploads(year,month,kind,file,stores,amount,user_id,at) VALUES($1,$2,'file',$3,$4,$5,$6,`+salesNow("$7")+`) RETURNING id`,
		in.Year, in.Month, in.File, count, total, user, tz).Scan(&id); err != nil {
		return 0, 0, personnelError(err)
	}
	if in.Days {
		// The split of the base month carries over when it does not depend on its dates: even or by the days of the week.
		if _, err = tx.ExecContext(ctx, `INSERT INTO sales_plan_days(year,month,store_id,method,weights,week,user_id,at)
 SELECT $1,$2,d.store_id,d.method,
  CASE WHEN d.method='even' THEN (SELECT jsonb_agg(1) FROM generate_series(1,$5::int))
  ELSE (SELECT jsonb_agg(d.week->((extract(isodow FROM make_date($1,$2,g))::int)-1) ORDER BY g) FROM generate_series(1,$5::int) g) END,
  d.week,$6,`+salesNow("$7")+`
 FROM sales_plan_days d WHERE d.year=$3 AND d.month=$4 AND d.store_id=ANY($8::uuid[])
  AND (d.method='even' OR d.method='week' AND jsonb_typeof(d.week)='array' AND jsonb_array_length(d.week)=7)
 ON CONFLICT (year,month,store_id) DO UPDATE SET method=EXCLUDED.method,weights=EXCLUDED.weights,week=EXCLUDED.week,user_id=EXCLUDED.user_id,at=EXCLUDED.at`,
			in.Year, in.Month, in.BaseYear, in.BaseMonth, time.Date(in.Year, time.Month(in.Month)+1, 0, 0, 0, 0, 0, time.UTC).Day(), user, tz, pq.Array(stores)); err != nil {
			return 0, 0, personnelError(err)
		}
	}
	return id, len(stores), personnelError(tx.Commit())
}

// salesWeekdayWeeks is how many weeks before today the weekday coefficients take.
const salesWeekdayWeeks = 8

// SalesWeekdays reads how the sales of the network (receipts and e-com) spread over the days of the week in the last
// eight weeks before today: the average day of each weekday to the average of them, rounded to hundredths. Fewer than
// four weeks of days with sales, or a weekday without them, give no coefficients.
func (s *Storage) SalesWeekdays(ctx context.Context, tz string) (models.SalesWeekdays, error) {
	out := models.SalesWeekdays{Weeks: salesWeekdayWeeks}
	rows, err := s.db.QueryContext(ctx, `WITH t AS (SELECT (`+salesNow("$1")+`)::date AS today),
 d AS (SELECT r.date::date AS day,sum(r.amount) AS s FROM receipts r,t WHERE r.date>=t.today-$2::int AND r.date<t.today GROUP BY 1
  UNION ALL SELECT e.delivery_date,sum(e.amount) FROM ecom_orders e,t WHERE e.delivery_date>=t.today-$2::int AND e.delivery_date<t.today AND `+ecomSale+` GROUP BY 1),
 days AS (SELECT day,sum(s) AS s FROM d GROUP BY 1 HAVING sum(s)>0)
 SELECT extract(isodow FROM day)::int-1,avg(s)::float8,count(*) FROM days GROUP BY 1`, tz, salesWeekdayWeeks*7)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	avg := make([]float64, 7)
	var days, weekdays int
	for rows.Next() {
		var wd, n int
		var v float64
		if err = rows.Scan(&wd, &v, &n); err != nil {
			return out, err
		}
		if wd >= 0 && wd < 7 && v > 0 {
			avg[wd] = v
			days += n
			weekdays++
		}
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	if weekdays < 7 || days < 28 {
		return out, nil
	}
	var mean float64
	for _, v := range avg {
		mean += v / 7
	}
	out.Coef = make([]float64, 7)
	for i, v := range avg {
		out.Coef[i] = math.Round(v/mean*100) / 100
	}
	return out, nil
}
