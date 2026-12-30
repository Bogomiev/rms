package postgres

import (
	"context"
	"database/sql"
	"encoding/json"

	"rms/internal/domain/models"
)

// Schedule reads «Графики и табели» for the days from..to: the open stores, their sellers (a blocked one while the days before
// it are shown), the days changed by hand, the marks of the badges, the corrected days of the timesheet and what was handed
// over for a period within the days.
func (s *Storage) Schedule(ctx context.Context, from, to string) (models.Schedule, error) {
	out := models.Schedule{From: from, To: to, Stores: []models.ScheduleStore{}, People: []models.SchedulePerson{}, Shifts: []models.WorkShift{},
		Marks: []models.WorkMark{}, Days: []models.TimesheetDay{}, Exports: []models.TimesheetExport{}}
	each := func(query string, scan func(*sql.Rows) error) error {
		rows, err := s.db.QueryContext(ctx, query, from, to)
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
	if err := each(`SELECT s.id::text,s.code,s.name,s.address,COALESCE(u.name,''),COALESCE(o.name,''),COALESCE(o.legal_entity,''),s.hours,
 COALESCE((SELECT jsonb_agg(jsonb_build_object('day',day,'open',is_open,'opens',COALESCE(to_char(opens,'HH24:MI'),''),'closes',COALESCE(to_char(closes,'HH24:MI'),''),'reason',reason) ORDER BY day)
  FROM store_special_days WHERE store_id=s.id AND day BETWEEN $1::date AND $2::date),'[]')
 FROM stores s LEFT JOIN users u ON u.id=s.tu_user_id LEFT JOIN store_owners o ON o.id=s.owner_id WHERE NOT `+closedStore("s")+` AND s.status<>'arch'
 ORDER BY NULLIF(substring(s.name from '^[0-9]+'),'')::bigint NULLS LAST,s.name`, func(r *sql.Rows) error {
		var v models.ScheduleStore
		var hours, days []byte
		if err := r.Scan(&v.ID, &v.Code, &v.Name, &v.Address, &v.TU, &v.Owner, &v.LegalEntity, &hours, &days); err != nil {
			return err
		}
		if len(hours) > 0 {
			if err := json.Unmarshal(hours, &v.Hours); err != nil {
				return err
			}
		}
		if err := json.Unmarshal(days, &v.SpecialDays); err != nil {
			return err
		}
		out.Stores = append(out.Stores, v)
		return nil
	}); err != nil {
		return out, err
	}
	if err := each(`SELECT id,name,post,phone,tab_no,store_id::text,rule,COALESCE(to_char(rule_from,'YYYY-MM-DD'),''),COALESCE(to_char(shift_from,'HH24:MI'),''),
 COALESCE(to_char(shift_to,'HH24:MI'),''),COALESCE(to_char(blocked_on,'YYYY-MM-DD'),''),COALESCE(NULLIF(badge,''),onec_badge),to_char(created_at,'YYYY-MM-DD')
 FROM executors WHERE type='seller' AND store_id IS NOT NULL AND (blocked_on IS NULL OR blocked_on>$1::date) AND $2<>'' ORDER BY id`, func(r *sql.Rows) error {
		var v models.SchedulePerson
		if err := r.Scan(&v.ID, &v.Name, &v.Post, &v.Phone, &v.TabNo, &v.StoreID, &v.Rule, &v.RuleFrom, &v.ShiftFrom, &v.ShiftTo, &v.Blocked, &v.Barcode, &v.Created); err != nil {
			return err
		}
		out.People = append(out.People, v)
		return nil
	}); err != nil {
		return out, err
	}
	if err := each(`SELECT executor_id,to_char(day,'YYYY-MM-DD'),COALESCE(store_id::text,''),absence FROM work_shifts WHERE day BETWEEN $1::date AND $2::date ORDER BY day,executor_id`, func(r *sql.Rows) error {
		var v models.WorkShift
		if err := r.Scan(&v.ExecutorID, &v.Day, &v.StoreID, &v.Absence); err != nil {
			return err
		}
		out.Shifts = append(out.Shifts, v)
		return nil
	}); err != nil {
		return out, err
	}
	// The seller goes out by the end of the day without a user (CloseSellers).
	if err := each(`WITH ev AS (SELECT e.id,v.store_id,v.at::date AS day,to_char(min(v.at) FILTER (WHERE v.kind='in'),'HH24:MI') AS came,
  (array_agg(CASE WHEN v.kind='out' THEN to_char(v.at,'HH24:MI') ELSE '' END ORDER BY v.at DESC,v.id DESC))[1] AS gone,
  (array_agg(v.kind='out' AND v.user_id IS NULL ORDER BY v.at DESC,v.id DESC))[1] AS auto
  FROM seller_events v JOIN executors e ON `+sellerOf("e", "v.seller_id")+` WHERE v.at>=$1::date AND v.at<$2::date+1 GROUP BY 1,2,3),
 ac AS (SELECT e.id,a.store_id,a.day,to_char(max(a.last_at),'HH24:MI') AS last FROM seller_activity a JOIN executors e ON `+sellerOf("e", "a.seller_id")+`
  WHERE a.day BETWEEN $1::date AND $2::date GROUP BY 1,2,3)
 SELECT id,to_char(day,'YYYY-MM-DD'),store_id::text,COALESCE(ev.came,''),COALESCE(ev.gone,''),COALESCE(ev.auto,false),COALESCE(ac.last,'')
 FROM ev FULL JOIN ac USING (id,store_id,day) ORDER BY day,id,came`, func(r *sql.Rows) error {
		var v models.WorkMark
		if err := r.Scan(&v.ExecutorID, &v.Day, &v.StoreID, &v.In, &v.Out, &v.Auto, &v.Last); err != nil {
			return err
		}
		out.Marks = append(out.Marks, v)
		return nil
	}); err != nil {
		return out, err
	}
	if err := each(`SELECT t.executor_id,to_char(t.day,'YYYY-MM-DD'),t.code,t.hours::float8,t.comment,COALESCE(u.name,''),to_char(t.updated_at,'YYYY-MM-DD"T"HH24:MI')
 FROM timesheet_days t LEFT JOIN users u ON u.id=t.updated_by WHERE t.day BETWEEN $1::date AND $2::date ORDER BY t.day,t.executor_id`, func(r *sql.Rows) error {
		var v models.TimesheetDay
		if err := r.Scan(&v.ExecutorID, &v.Day, &v.Code, &v.Hours, &v.Comment, &v.User, &v.At); err != nil {
			return err
		}
		out.Days = append(out.Days, v)
		return nil
	}); err != nil {
		return out, err
	}
	err := each(`SELECT t.store_id::text,to_char(t.date_from,'YYYY-MM-DD'),to_char(t.date_to,'YYYY-MM-DD'),t.sig,COALESCE(u.name,''),to_char(t.exported_at,'YYYY-MM-DD"T"HH24:MI')
 FROM timesheet_exports t LEFT JOIN users u ON u.id=t.exported_by WHERE t.date_from>=$1::date AND t.date_to<=$2::date ORDER BY t.store_id,t.date_from,t.date_to`, func(r *sql.Rows) error {
		var v models.TimesheetExport
		if err := r.Scan(&v.StoreID, &v.From, &v.To, &v.Sig, &v.User, &v.At); err != nil {
			return err
		}
		out.Exports = append(out.Exports, v)
		return nil
	})
	return out, err
}

// SaveShifts keeps the days changed by hand; Rule — the day follows the rule again.
func (s *Storage) SaveShifts(ctx context.Context, list []models.WorkShift, user int64, tz string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, v := range list {
		if v.Rule {
			_, err = tx.ExecContext(ctx, "DELETE FROM work_shifts WHERE executor_id=$1 AND day=$2::date", v.ExecutorID, v.Day)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO work_shifts(executor_id,day,store_id,absence,updated_by,updated_at) VALUES($1,$2::date,NULLIF($3,'')::uuid,$4,$5,`+salesNow("$6")+`)
 ON CONFLICT (executor_id,day) DO UPDATE SET store_id=EXCLUDED.store_id,absence=EXCLUDED.absence,updated_by=EXCLUDED.updated_by,updated_at=EXCLUDED.updated_at`,
				v.ExecutorID, v.Day, v.StoreID, v.Absence, user, tz)
		}
		if err != nil {
			return personnelError(err)
		}
	}
	return personnelError(tx.Commit())
}

// SavePersonSchedule changes the rule and the shift of a seller. The past days of the old rule stay as they were: those before
// today, and before the new rule starts, are kept as shifts of the store.
func (s *Storage) SavePersonSchedule(ctx context.Context, id int64, in models.SchedulePersonInput, today string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO work_shifts(executor_id,day,store_id,updated_at) SELECT e.id,d::date,e.store_id,CURRENT_TIMESTAMP FROM executors e
 CROSS JOIN LATERAL generate_series(GREATEST(e.rule_from,$2::date-400),LEAST($2::date,COALESCE(NULLIF($4,'')::date,$2::date))-1,interval '1 day') d
 WHERE e.id=$1 AND e.store_id IS NOT NULL AND e.rule<>'man' AND (e.rule<>$3 OR e.rule_from IS DISTINCT FROM NULLIF($4,'')::date)
 AND CASE e.rule WHEN 'c' THEN (d::date-e.rule_from)%4<2 ELSE EXTRACT(isodow FROM d)<6 END ON CONFLICT DO NOTHING`, id, today, in.Rule, in.RuleFrom); err != nil {
		return personnelError(err)
	}
	if err = affected(tx.ExecContext(ctx, `UPDATE executors SET post=$2,phone=$3,rule=$4,rule_from=NULLIF($5,'')::date,shift_from=NULLIF($6,'')::time,shift_to=NULLIF($7,'')::time
 WHERE id=$1 AND type='seller'`, id, in.Post, in.Phone, in.Rule, in.RuleFrom, in.ShiftFrom, in.ShiftTo)); err != nil {
		return err
	}
	return personnelError(tx.Commit())
}

// SaveTimesheetDay keeps a corrected day; DeleteTimesheetDay returns it to the marks.
func (s *Storage) SaveTimesheetDay(ctx context.Context, v models.TimesheetDay, user int64, tz string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO timesheet_days(executor_id,day,code,hours,comment,updated_by,updated_at) VALUES($1,$2::date,$3,$4,$5,$6,`+salesNow("$7")+`)
 ON CONFLICT (executor_id,day) DO UPDATE SET code=EXCLUDED.code,hours=EXCLUDED.hours,comment=EXCLUDED.comment,updated_by=EXCLUDED.updated_by,updated_at=EXCLUDED.updated_at`,
		v.ExecutorID, v.Day, v.Code, v.Hours, v.Comment, user, tz)
	return personnelError(err)
}
func (s *Storage) DeleteTimesheetDay(ctx context.Context, executor int64, day string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM timesheet_days WHERE executor_id=$1 AND day=$2::date", executor, day)
	return personnelError(err)
}

// SaveTimesheetExports marks the timesheets of the stores handed over; a new one replaces the one of the same period.
func (s *Storage) SaveTimesheetExports(ctx context.Context, in models.TimesheetExportInput, user int64, tz string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, v := range in.Stores {
		if _, err = tx.ExecContext(ctx, `INSERT INTO timesheet_exports(store_id,date_from,date_to,sig,exported_by,exported_at) VALUES($1::uuid,$2::date,$3::date,$4,$5,`+salesNow("$6")+`)
 ON CONFLICT (store_id,date_from,date_to) DO UPDATE SET sig=EXCLUDED.sig,exported_by=EXCLUDED.exported_by,exported_at=EXCLUDED.exported_at`, v.StoreID, in.From, in.To, v.Sig, user, tz); err != nil {
			return personnelError(err)
		}
	}
	return personnelError(tx.Commit())
}
