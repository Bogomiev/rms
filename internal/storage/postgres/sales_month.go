package postgres

import (
	"context"
	"time"

	"rms/internal/domain/models"
)

// SalesMonthData reads the month to date of every open store: the plan of the month by day, the sales (receipts and
// e-com orders delivered, cancelled ones aside) of today, of yesterday and of the days before, and the usual pace by
// now. The widget of a store shows its month and its place in the network by it.
func (s *Storage) SalesMonthData(ctx context.Context, tz string) (models.SalesMonthData, error) {
	var out models.SalesMonthData
	var now time.Time
	if err := s.db.QueryRowContext(ctx, "SELECT "+salesNow("$1"), tz).Scan(&now); err != nil {
		return out, err
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	out.Date, out.Day, out.Days = today.Format(time.DateOnly), today.Day(), first.AddDate(0, 1, -1).Day()

	rows, err := s.db.QueryContext(ctx, `SELECT id::text,name FROM stores s WHERE NOT `+closedStore("s"))
	if err != nil {
		return out, err
	}
	index := map[string]int{}
	for rows.Next() {
		var v models.SalesMonthStore
		if err = rows.Scan(&v.StoreID, &v.Name); err != nil {
			rows.Close()
			return out, err
		}
		index[v.StoreID] = len(out.Stores)
		out.Stores = append(out.Stores, v)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return out, err
	}
	store := func(id string) *models.SalesMonthStore {
		if i, ok := index[id]; ok {
			return &out.Stores[i]
		}
		return nil
	}

	// The plans: the plan of the month spread over its days.
	rows, err = s.db.QueryContext(ctx, `SELECT p.store_id::text,p.amount,p.periods,d.weights FROM sales_plans p
 LEFT JOIN sales_plan_days d ON d.year=p.year AND d.month=p.month AND d.store_id=p.store_id
 WHERE p.year=$1 AND p.month=$2 AND p.amount IS NOT NULL`, today.Year(), int(today.Month()))
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var id string
		var amount int64
		var rawPeriods, rawWeights []byte
		if err = rows.Scan(&id, &amount, &rawPeriods, &rawWeights); err != nil {
			rows.Close()
			return out, err
		}
		periods, weights, err := planParts(rawPeriods, rawWeights)
		if err != nil {
			rows.Close()
			return out, err
		}
		v := store(id)
		if v == nil {
			continue
		}
		v.HasPlan = true
		for i, p := range MonthPlan(amount, periods, weights, today.Year(), int(today.Month())) {
			v.PlanMonth += p
			switch {
			case i+1 == out.Day:
				v.PlanToday = p
			case i+1 < out.Day:
				v.PlanPast += p
				if i+1 < out.Day-1 {
					v.PlanBefore += p
				}
			}
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return out, err
	}

	// The sales of the month by store: today (2), yesterday (1) and before (0).
	day, next, yesterday := out.Date, today.AddDate(0, 0, 1).Format(time.DateOnly), today.AddDate(0, 0, -1).Format(time.DateOnly)
	for _, q := range []string{
		`SELECT store_id::text,CASE WHEN date>=$2::date THEN 2 WHEN date>=$3::date THEN 1 ELSE 0 END,COALESCE(sum(amount),0)::float8
 FROM receipts WHERE date>=$1::date AND date<$4::date AND store_id IS NOT NULL GROUP BY 1,2`,
		`SELECT store_id::text,CASE WHEN delivery_date>=$2::date THEN 2 WHEN delivery_date>=$3::date THEN 1 ELSE 0 END,COALESCE(sum(amount),0)::float8
 FROM ecom_orders WHERE delivery_date>=$1::date AND delivery_date<$4::date AND store_id IS NOT NULL AND ` + ecomSale + ` GROUP BY 1,2`,
	} {
		rows, err := s.db.QueryContext(ctx, q, first.Format(time.DateOnly), day, yesterday, next)
		if err != nil {
			return out, err
		}
		for rows.Next() {
			var id string
			var bucket int
			var sum float64
			if err = rows.Scan(&id, &bucket, &sum); err != nil {
				rows.Close()
				return out, err
			}
			v := store(id)
			if v == nil {
				continue
			}
			switch bucket {
			case 2:
				v.SumToday += sum
			case 1:
				v.SumPast += sum
			default:
				v.SumPast += sum
				v.SumBefore += sum
			}
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return out, err
		}
	}

	paces, err := s.storePaces(ctx, day, now.Format("15:04:05"))
	if err != nil {
		return out, err
	}
	for id, pace := range paces {
		if v := store(id); v != nil {
			p := pace
			v.Pace = &p
		}
	}
	return out, nil
}

// storePaces is the usual pace of every store with history: of its retail sales of the last four weeks (at least
// three days with sales), the share made by this time of the day ($1 — today, $2 — the time).
func (s *Storage) storePaces(ctx context.Context, day, clock string) (map[string]float64, error) {
	rows, err := s.db.QueryContext(ctx, `WITH d AS (SELECT store_id,date::date AS day,sum(amount) AS total,COALESCE(sum(amount) FILTER (WHERE date::time<=$2::time),0) AS part
 FROM receipts WHERE date>=$1::date-28 AND date<$1::date AND store_id IS NOT NULL GROUP BY 1,2 HAVING sum(amount)>0)
 SELECT store_id::text,(sum(part)/sum(total))::float8 FROM d GROUP BY store_id HAVING count(*)>=3`, day, clock)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var id string
		var pace float64
		if err = rows.Scan(&id, &pace); err != nil {
			return nil, err
		}
		out[id] = pace
	}
	return out, rows.Err()
}
