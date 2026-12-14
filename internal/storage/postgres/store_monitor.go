package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

// StoreMonitor reads the monitoring of the stores: every open store with its sales today by channel against the plan
// of the day, the time of the last receipt, the usual pace by now and the tasks of the day. The same figures as the
// dashboard widget of a store (StoreSales), for all the stores at once. Yesterday shows the day before as a whole: its
// sales, its plan, the tasks started that day; no usual pace. Month (period «month») adds up the sales since the 1st with
// today against the plan of those days (Pace — the share of it usually done by now) and gives the plan of the month;
// no tasks or sellers: they are of a day.
func (s *Storage) StoreMonitor(ctx context.Context, tz, period string) (models.StoreMonitor, error) {
	yesterday, month := period == "yesterday", period == "month"
	out := models.StoreMonitor{Stores: []models.StoreMonitorStore{}}
	var now time.Time
	if err := s.db.QueryRowContext(ctx, "SELECT "+salesNow("$1"), tz).Scan(&now); err != nil {
		return out, err
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	out.Day = "today"
	if yesterday {
		today, out.Day = today.AddDate(0, 0, -1), "yesterday"
	}
	day, next := today.Format(time.DateOnly), today.AddDate(0, 0, 1).Format(time.DateOnly)
	out.Now, out.Date = now.Format("15:04"), day
	from := day
	if month {
		from, out.Day = time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), "month"
		out.From = from
	}

	index := map[string]int{}
	store := func(id string) *models.StoreMonitorStore {
		if i, ok := index[id]; ok {
			return &out.Stores[i]
		}
		return nil
	}
	// each runs a query and hands its rows to scan, which puts the figures to the store of the row.
	each := func(query string, args []any, scan func(*sql.Rows) error) error {
		rows, err := s.db.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err = scan(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}

	// The open stores (not closed in 1C, not archived in the directory) with their region, manager and hours of the day,
	// and the card: the date of the status, the format, the owner, the hours of the week.
	weekday := (int(today.Weekday()) + 6) % 7
	err := each(`SELECT s.id::text,s.code,s.name,s.address,s.status,COALESCE(r.name,''),COALESCE(u.name,''),s.hours,
 sd.is_open,COALESCE(to_char(sd.opens,'HH24:MI'),''),COALESCE(to_char(sd.closes,'HH24:MI'),''),COALESCE(sd.reason,''),
 COALESCE(to_char(s.status_date,'YYYY-MM-DD'),''),COALESCE(s.format,''),COALESCE(o.name,''),COALESCE(o.legal_entity,''),COALESCE(o.franchise,false),COALESCE(s.owner_id,0)
 FROM stores s LEFT JOIN regions r ON r.id=s.region_id LEFT JOIN users u ON u.id=s.tu_user_id LEFT JOIN store_owners o ON o.id=s.owner_id
 LEFT JOIN store_special_days sd ON sd.store_id=s.id AND sd.day=$1::date
 WHERE NOT `+closedStore("s")+` AND s.status<>'arch'
 ORDER BY NULLIF(substring(s.name from '^[0-9]+'),'')::bigint NULLS LAST,s.name`, []any{day}, func(r *sql.Rows) error {
		v := models.StoreMonitorStore{Tasks: []models.StoreMonitorTask{}, Sellers: []models.StoreMonitorSeller{}, SpecialDays: []models.StoreSpecialDay{}}
		var hours []byte
		var special sql.NullBool
		var opens, closes string
		if err := r.Scan(&v.StoreID, &v.Code, &v.Name, &v.Address, &v.Status, &v.Region, &v.TU, &hours, &special, &opens, &closes, &v.Special,
			&v.StatusDate, &v.Format, &v.Owner, &v.LegalEntity, &v.Franchise, &v.OwnerID); err != nil {
			return err
		}
		if len(hours) > 0 && string(hours) != "null" {
			var h models.StoreHours
			if err := json.Unmarshal(hours, &h); err != nil {
				return err
			}
			v.Hours = &h
		}
		switch {
		case special.Valid:
			v.DayOff, v.Opens, v.Closes = !special.Bool, opens, closes
			if v.Special == "" {
				v.Special = "особый день"
			}
		case v.Hours != nil:
			if d := v.Hours[weekday]; d != nil {
				v.Opens, v.Closes = d[0], d[1]
			} else {
				v.DayOff = true
			}
		}
		index[v.StoreID] = len(out.Stores)
		out.Stores = append(out.Stores, v)
		return nil
	})
	if err != nil {
		return out, err
	}

	// ОРП: the retail sales report of yesterday (the day before today) of the stores that sold yesterday — as the sales
	// of the store take it (by the date of its shift).
	if !month {
		prev := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1).Format(time.DateOnly)
		err = each(`SELECT r.store_id::text,EXISTS(SELECT 1 FROM retail_sales_reports o WHERE o.store_id=r.store_id AND COALESCE(o.shift_date,o.date::date)=$1::date)
 FROM receipts r WHERE r.date>=$1::date AND r.date<$1::date+1 AND r.store_id IS NOT NULL GROUP BY r.store_id`, []any{prev}, func(r *sql.Rows) error {
			var id string
			var report bool
			if err := r.Scan(&id, &report); err != nil {
				return err
			}
			if v := store(id); v != nil {
				v.Report = &report
			}
			return nil
		})
		if err != nil {
			return out, err
		}
	}

	// The special days of the stores from the day shown on (the card of a store).
	err = each(`SELECT store_id::text,to_char(day,'YYYY-MM-DD'),is_open,COALESCE(to_char(opens,'HH24:MI'),''),COALESCE(to_char(closes,'HH24:MI'),''),reason
 FROM store_special_days WHERE day>=$1::date ORDER BY store_id,day`, []any{day}, func(r *sql.Rows) error {
		var id string
		var d models.StoreSpecialDay
		if err := r.Scan(&id, &d.Day, &d.Open, &d.Opens, &d.Closes, &d.Reason); err != nil {
			return err
		}
		if v := store(id); v != nil {
			v.SpecialDays = append(v.SpecialDays, d)
		}
		return nil
	})
	if err != nil {
		return out, err
	}

	// Retail: the receipts of the period and the times of the first and the last one of the day.
	err = each(`SELECT store_id::text,COALESCE(sum(amount),0)::float8,count(*),COALESCE(sum(number_items),0),
 COALESCE(to_char(max(date) FILTER (WHERE date>=$3::date),'HH24:MI'),''),COALESCE(to_char(min(date) FILTER (WHERE date>=$3::date),'HH24:MI'),'')
 FROM receipts WHERE date>=$1::date AND date<$2::date AND store_id IS NOT NULL GROUP BY store_id`, []any{from, next, day}, func(r *sql.Rows) error {
		var id, last, first string
		var c models.SalesChannel
		if err := r.Scan(&id, &c.Sum, &c.Count, &c.Lines, &last, &first); err != nil {
			return err
		}
		if v := store(id); v != nil {
			v.Retail, v.LastReceipt, v.FirstReceipt = c, last, first
		}
		return nil
	})
	if err != nil {
		return out, err
	}

	// E-com: the orders delivered in the period, cancelled ones aside.
	err = each(`SELECT store_id::text,COALESCE(sum(amount),0)::float8,count(*),COALESCE(sum(number_items),0)
 FROM ecom_orders WHERE delivery_date>=$1::date AND delivery_date<=$2::date AND store_id IS NOT NULL AND `+ecomSale+` GROUP BY store_id`, []any{from, day}, func(r *sql.Rows) error {
		var id string
		var c models.SalesChannel
		if err := r.Scan(&id, &c.Sum, &c.Count, &c.Lines); err != nil {
			return err
		}
		if v := store(id); v != nil {
			v.Ecom = c
		}
		return nil
	})
	if err != nil {
		return out, err
	}

	// The plan of the day: the plan of the month spread over its days; the month — the plan of the days since the 1st
	// with today (before — of the days before today), and of the whole month.
	type monthPart struct{ before, today float64 }
	parts := map[string]monthPart{}
	err = each(`SELECT p.store_id::text,p.amount,p.periods,d.weights FROM sales_plans p
 LEFT JOIN sales_plan_days d ON d.year=p.year AND d.month=p.month AND d.store_id=p.store_id
 WHERE p.year=$1 AND p.month=$2 AND p.amount IS NOT NULL`, []any{today.Year(), int(today.Month())}, func(r *sql.Rows) error {
		var id string
		var amount int64
		var rawPeriods, rawWeights []byte
		if err := r.Scan(&id, &amount, &rawPeriods, &rawWeights); err != nil {
			return err
		}
		periods, weights, err := planParts(rawPeriods, rawWeights)
		if err != nil {
			return err
		}
		if v := store(id); v != nil {
			days := MonthPlan(amount, periods, weights, today.Year(), int(today.Month()))
			p := days[today.Day()-1]
			if month {
				var before, total float64
				for i, d := range days {
					if i < today.Day()-1 {
						before += d
					}
					total += d
				}
				parts[id] = monthPart{before, p}
				p += before
				v.MonthPlan = &total
			}
			v.Plan = &p
		}
		return nil
	})
	if err != nil {
		return out, err
	}

	// The usual pace by now (today only: yesterday is a whole day).
	if !yesterday {
		paces, err := s.storePaces(ctx, day, now.Format("15:04:05"))
		if err != nil {
			return out, err
		}
		for id, pace := range paces {
			if v := store(id); v != nil && !month {
				p := pace
				v.Pace = &p
			}
		}
		// The month: the days before today whole and today as usual by now (without history — nothing of today).
		for id, part := range parts {
			if v := store(id); v != nil && v.Plan != nil && *v.Plan > 0 {
				p := (part.before + part.today*paces[id]) / *v.Plan
				v.Pace = &p
			}
		}
	}
	if month {
		return out, nil
	}

	// The sellers of the day: who came in (the badge) and went out, in the order of the events.
	err = each(`SELECT store_id::text,seller_id,seller_name,kind,to_char(at,'HH24:MI') FROM seller_events
 WHERE at>=$1::date AND at<$2::date ORDER BY store_id,at,id`, []any{day, next}, func(r *sql.Rows) error {
		var id, seller, name, kind, at string
		if err := r.Scan(&id, &seller, &name, &kind, &at); err != nil {
			return err
		}
		if v := store(id); v != nil {
			v.Sellers = sellerEvent(v.Sellers, seller, name, kind, at)
		}
		return nil
	})
	if err != nil {
		return out, err
	}

	// The activity of the sellers that day: the last action; a seller with actions but no badge scanned that day (chosen
	// on the device the day before) is shown too.
	err = each(`SELECT store_id::text,seller_id,seller_name,to_char(last_at,'HH24:MI') FROM seller_activity WHERE day=$1::date ORDER BY store_id,last_at`,
		[]any{day}, func(r *sql.Rows) error {
			var id, seller, name, at string
			if err := r.Scan(&id, &seller, &name, &at); err != nil {
				return err
			}
			if v := store(id); v != nil {
				v.Sellers = sellerActivity(v.Sellers, seller, name, at)
			}
			return nil
		})
	if err != nil {
		return out, err
	}

	// The tasks of the day as the stores see them (TaskCurrent), done ones too: started today, and the open
	// «Стопперы» and «Печать ценников» of earlier days; «Печать ценников» while it has tags to print or printed today.
	// Yesterday: the tasks started that day as they ended («Печать ценников» is a standing task: not a task of a day).
	// The tasks a store added by hand (manual) are not shown: only those given to the stores.
	tasks := `SELECT t.store_id::text,tt.name,tt.short_name,tt.service,t.status,to_char(t.start,'HH24:MI'),
 CASE WHEN tt.service='price_print' THEN `+priceTagPendingTags+` END
 FROM tasks t JOIN task_types tt ON tt.id=t.type_id
 WHERE t.status<>'cancelled' AND NOT t.manual AND t.start<$2::timestamp AND t.start<=$3::timestamp
 AND (t.start>=$1::timestamp OR tt.service IN `+oneActiveServices+` AND t.status IN ('new','in_progress'))
 AND (tt.service<>'price_print' OR `+priceTagShown("$1")+`)
 ORDER BY tt.sort_order,t.start,t.id`
	if yesterday {
		tasks = `SELECT t.store_id::text,tt.name,tt.short_name,tt.service,t.status,to_char(t.start,'HH24:MI'),NULL::bigint
 FROM tasks t JOIN task_types tt ON tt.id=t.type_id
 WHERE t.status<>'cancelled' AND NOT t.manual AND t.start>=$1::timestamp AND t.start<$2::timestamp AND $3::timestamp IS NOT NULL AND tt.service<>'price_print'
 ORDER BY tt.sort_order,t.start,t.id`
	}
	err = each(tasks, []any{day, next, now.Format("2006-01-02 15:04:05")}, func(r *sql.Rows) error {
		var id string
		var v models.StoreMonitorTask
		var pending sql.NullInt64
		if err := r.Scan(&id, &v.Name, &v.ShortName, &v.Service, &v.Status, &v.Start, &pending); err != nil {
			return err
		}
		if pending.Valid {
			v.Pending = &pending.Int64
		}
		if target := store(id); target != nil {
			target.Tasks = append(target.Tasks, v)
		}
		return nil
	})
	if err != nil {
		return out, err
	}

	// «Приёмка»: the receipts of goods shipped to a store by the end of the day (by now today) and not accepted before
	// the day — those carried over from the days before too. Pending — those not accepted by now, Later — those of a past
	// day accepted after it (they are accepted, but late). Done when all of them are accepted by now; started when some
	// were accepted; Start — the first shipment of the day (00:00 — carried over).
	err = each(`SELECT store_id::text,count(*),count(*) FILTER (WHERE accepted_at IS NULL OR accepted_at>$3::timestamp),
 count(*) FILTER (WHERE accepted_at>=$1::timestamp AND accepted_at<=$3::timestamp),
 count(*) FILTER (WHERE accepted_at>=$2::timestamp AND accepted_at<=$3::timestamp),
 to_char(min(GREATEST(shipped_at,$1::timestamp)),'HH24:MI')
 FROM goods_receipts WHERE shipped_at<$2::timestamp AND shipped_at<=$3::timestamp AND (accepted_at IS NULL OR accepted_at>=$1::timestamp)
 GROUP BY store_id`, []any{day, next, now.Format("2006-01-02 15:04:05")}, func(r *sql.Rows) error {
		var id string
		var total, pending, accepted, later int64
		v := models.StoreMonitorTask{Name: models.ReceiptTaskName, ShortName: models.ReceiptTaskName, Service: models.ReceiptTaskService, Status: "new"}
		if err := r.Scan(&id, &total, &pending, &accepted, &later, &v.Start); err != nil {
			return err
		}
		if pending == 0 {
			v.Status = "completed"
		} else if accepted > 0 {
			v.Status = "in_progress"
		}
		v.Pending, v.Total = &pending, &total
		if later > 0 {
			v.Later = &later
		}
		if target := store(id); target != nil {
			target.Tasks = append(target.Tasks, v)
		}
		return nil
	})
	return out, err
}

// sellerActivity puts the last action of a seller into the sellers of a store (a seller not among them is added).
func sellerActivity(list []models.StoreMonitorSeller, seller, name, at string) []models.StoreMonitorSeller {
	for i := range list {
		if list[i].SellerID == seller {
			list[i].Active = at
			return list
		}
	}
	return append(list, models.StoreMonitorSeller{SellerID: seller, Name: name, Active: at})
}

// sellerEvent takes an event of a seller into the sellers of a store: the first «in» is the time the seller came in, an
// «out» after it the time the seller went out; an «in» after an «out» brings the seller back in.
func sellerEvent(list []models.StoreMonitorSeller, seller, name, kind, at string) []models.StoreMonitorSeller {
	for i := range list {
		if list[i].SellerID != seller {
			continue
		}
		if kind == "out" {
			list[i].Out = at
		} else {
			list[i].Out = ""
		}
		return list
	}
	v := models.StoreMonitorSeller{SellerID: seller, Name: name, In: at}
	if kind == "out" {
		v.In, v.Out = "", at
	}
	return append(list, v)
}

// StoreHoursSales is the sales of a store by hour on the day (the time of the stores): the receipts of every hour and the
// share of the sales of a day the store usually makes in it (the last four weeks before the day).
func (s *Storage) StoreHoursSales(ctx context.Context, store, day string) (models.StoreHoursSales, error) {
	out := models.StoreHoursSales{StoreID: store, Date: day, Hours: []models.HourSales{}}
	var exists bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM stores WHERE id=$1::uuid)", store).Scan(&exists); err != nil {
		return out, err
	}
	if !exists {
		return out, storage.ErrNotFound
	}
	rows, err := s.db.QueryContext(ctx, `WITH f AS (SELECT extract(hour FROM date)::int h,sum(amount) s FROM receipts
  WHERE store_id=$1::uuid AND date>=$2::date AND date<$2::date+1 GROUP BY 1),
 d AS (SELECT extract(hour FROM date)::int h,sum(amount) s FROM receipts WHERE store_id=$1::uuid AND date>=$2::date-28 AND date<$2::date GROUP BY 1),
 t AS (SELECT NULLIF(sum(s),0) total FROM d)
 SELECT g.h,COALESCE(f.s,0)::float8,COALESCE(d.s/t.total,0)::float8 FROM generate_series(0,23) g(h)
 LEFT JOIN f ON f.h=g.h LEFT JOIN d ON d.h=g.h CROSS JOIN t ORDER BY g.h`, store, day)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var v models.HourSales
		if err := rows.Scan(&v.Hour, &v.Fact, &v.Usual); err != nil {
			return out, err
		}
		out.Hours = append(out.Hours, v)
	}
	return out, rows.Err()
}
