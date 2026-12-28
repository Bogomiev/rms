package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/lib/pq"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

// «Журналы температур»: the checks of the stores and the readings of their units (migration 059).

// temperatureUnits joins the units (e) with a temperature mode: of the model (m), else of its type (t).
const temperatureUnits = `store_equipment e JOIN equipment_models m ON m.id=e.model_id JOIN equipment_types t ON t.id=e.type_id AND t.temp_set IS NOT NULL`

func temperatureStamp(column string) string {
	return "COALESCE(to_char(" + column + `,'YYYY-MM-DD"T"HH24:MI:SS'),'')`
}

// TemperatureStores lists the stores (store "" — all) with their hours on the day, a special day over the usual ones, and
// the last slot handed in.
func (s *Storage) TemperatureStores(ctx context.Context, day, store string) ([]models.TemperatureStore, error) {
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return nil, storage.ErrInvalid
	}
	weekday := (int(date.Weekday()) + 6) % 7
	rows, err := s.db.QueryContext(ctx, `SELECT s.id::text,s.code,s.name,s.address,COALESCE(r.name,''),COALESCE(u.name,''),s.format,s.status,s.testing,s.hours,
 sd.is_open,COALESCE(to_char(sd.opens,'HH24:MI'),''),COALESCE(to_char(sd.closes,'HH24:MI'),''),
 (SELECT count(*) FROM store_equipment e WHERE e.store_id=s.id),c.n,COALESCE(to_char(c.day,'YYYY-MM-DD'),''),`+temperatureStamp("l.taken_at")+`
 FROM stores s LEFT JOIN regions r ON r.id=s.region_id LEFT JOIN users u ON u.id=s.tu_user_id
 LEFT JOIN store_special_days sd ON sd.store_id=s.id AND sd.day=$1::date
 LEFT JOIN LATERAL (SELECT count(*) n,min(e.created_at)::date AS day FROM `+temperatureUnits+` WHERE e.store_id=s.id) c ON true
 LEFT JOIN LATERAL (SELECT max(taken_at) taken_at FROM temperature_checks WHERE store_id=s.id AND slot<>'control'
  AND day=(SELECT max(day) FROM temperature_checks WHERE store_id=s.id AND slot<>'control')) l ON true
 WHERE NOT `+closedStore("s")+` AND s.status<>'arch' AND ($2='' OR s.id=NULLIF($2,'')::uuid)
 ORDER BY s.code,s.id`, day, store)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.TemperatureStore{}
	for rows.Next() {
		var v models.TemperatureStore
		var hours []byte
		var special sql.NullBool
		var opens, closes string
		if err := rows.Scan(&v.ID, &v.Code, &v.Name, &v.Address, &v.Region, &v.TU, &v.Format, &v.Status, &v.Testing, &hours, &special, &opens, &closes,
			&v.Units, &v.Cold, &v.ColdDay, &v.Last); err != nil {
			return nil, err
		}
		if special.Valid {
			v.DayOff, v.Opens, v.Closes = !special.Bool, opens, closes
		} else if len(hours) > 0 && string(hours) != "null" {
			var week models.StoreHours
			if err := json.Unmarshal(hours, &week); err != nil {
				return nil, fmt.Errorf("hours of the store %s: %w", v.ID, err)
			}
			if d := week[weekday]; d != nil {
				v.Opens, v.Closes = d[0], d[1]
			} else {
				v.DayOff = true
			}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// TemperatureUnits lists the units with a temperature mode by store, type and number; store "" — of all the stores, unit 0 —
// all of them.
func (s *Storage) TemperatureUnits(ctx context.Context, store string, unit int64) ([]models.TemperatureUnit, error) {
	column := func(name string) string {
		return "CASE WHEN m.temp_set IS NULL THEN t." + name + " ELSE m." + name + " END"
	}
	rows, err := s.db.QueryContext(ctx, `SELECT e.id,e.store_id::text,e.type_id,e.no,COALESCE(NULLIF(btrim(e.name),''),m.name),e.place,
 `+column("temp_set")+`::float8,`+column("temp_lo")+`::float8,`+column("temp_hi")+`::float8,`+column("alarm_lo")+`::float8,`+column("alarm_hi")+`::float8,`+column("alarm_delay")+`
 FROM `+temperatureUnits+` WHERE ($1='' OR e.store_id=NULLIF($1,'')::uuid) AND ($2::bigint=0 OR e.id=$2) ORDER BY e.store_id,e.type_id,e.no`, store, unit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.TemperatureUnit{}
	for rows.Next() {
		var v models.TemperatureUnit
		if err := rows.Scan(&v.ID, &v.StoreID, &v.TypeID, &v.No, &v.Name, &v.Place, &v.Mode.Set, &v.Mode.Lo, &v.Mode.Hi, &v.Mode.AlarmLo, &v.Mode.AlarmHi, &v.Mode.Delay); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// TemperatureChecks lists the slots handed in on the day.
func (s *Storage) TemperatureChecks(ctx context.Context, day, store string) ([]models.TemperatureCheck, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT store_id::text,slot,`+temperatureStamp("taken_at")+`,`+temperatureStamp("due")+`,`+temperatureStamp("fixed_at")+`,room::float8,employee
 FROM temperature_checks WHERE day=$1::date AND slot<>'control' AND ($2='' OR store_id=NULLIF($2,'')::uuid)`, day, store)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.TemperatureCheck{}
	for rows.Next() {
		v := models.TemperatureCheck{Day: day}
		if err := rows.Scan(&v.StoreID, &v.Slot, &v.At, &v.Due, &v.FixedAt, &v.Room, &v.Employee); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Storage) temperatureReadings(ctx context.Context, where string, args ...any) ([]models.TemperatureReading, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.unit_id,`+temperatureStamp("r.taken_at")+`,c.slot,r.value::float8,r.state,r.reported,c.employee
 FROM temperature_readings r JOIN temperature_checks c ON c.id=r.check_id `+where+` ORDER BY r.taken_at,c.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.TemperatureReading{}
	for rows.Next() {
		var v models.TemperatureReading
		if err := rows.Scan(&v.UnitID, &v.At, &v.Slot, &v.Value, &v.State, &v.Reported, &v.Employee); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// TemperatureReadings lists the readings of the days in order of time: of a store, of a unit (0 — of all).
func (s *Storage) TemperatureReadings(ctx context.Context, from, to, store string, unit int64) ([]models.TemperatureReading, error) {
	return s.temperatureReadings(ctx, `WHERE c.day BETWEEN $1::date AND $2::date AND ($3='' OR c.store_id=NULLIF($3,'')::uuid) AND ($4::bigint=0 OR r.unit_id=$4)`, from, to, store, unit)
}

// TemperatureProblems lists the readings of the units whose last one is not the norm, since the last norm of each.
func (s *Storage) TemperatureProblems(ctx context.Context, store string) ([]models.TemperatureReading, error) {
	return s.temperatureReadings(ctx, `JOIN (SELECT e.id,(SELECT max(o.taken_at) FROM temperature_readings o WHERE o.unit_id=e.id AND o.state='ok') ok_at
  FROM `+temperatureUnits+`
  CROSS JOIN LATERAL (SELECT state FROM temperature_readings x WHERE x.unit_id=e.id ORDER BY x.taken_at DESC,x.check_id DESC LIMIT 1) z
  WHERE z.state<>'ok' AND ($1='' OR e.store_id=NULLIF($1,'')::uuid)) p ON p.id=r.unit_id AND (p.ok_at IS NULL OR r.taken_at>p.ok_at)`, store)
}

// TemperatureStarted is the day of the first check of the network ("" — none yet); the testing stores do not begin it.
func (s *Storage) TemperatureStarted(ctx context.Context) (string, error) {
	var day string
	err := s.db.QueryRowContext(ctx, "SELECT COALESCE(to_char(min(day),'YYYY-MM-DD'),'') FROM temperature_checks WHERE NOT testing").Scan(&day)
	return day, err
}

// SaveTemperatureCheck adds a check with its readings, or corrects the slot handed in (fix): its readings, room and employee.
// The requests of the equipment change with it. A slot handed in already or a request changed meanwhile — ErrConflict.
func (s *Storage) SaveTemperatureCheck(ctx context.Context, c models.TemperatureCheck, fix bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	if fix {
		err = tx.QueryRowContext(ctx, `UPDATE temperature_checks SET room=$4,employee=$5,user_id=$6,fixed_at=$7::timestamp
 WHERE store_id=$1::uuid AND day=$2::date AND slot=$3 RETURNING id`, c.StoreID, c.Day, c.Slot, c.Room, c.Employee, c.UserID, c.FixedAt).Scan(&id)
		if err == nil {
			_, err = tx.ExecContext(ctx, "DELETE FROM temperature_readings WHERE check_id=$1", id)
		}
	} else {
		err = tx.QueryRowContext(ctx, `INSERT INTO temperature_checks(store_id,day,slot,taken_at,due,room,employee,user_id,testing)
 VALUES($1::uuid,$2::date,$3,$4::timestamp,NULLIF($5,'')::timestamp,$6,$7,$8,(SELECT testing FROM stores WHERE id=$1::uuid)) RETURNING id`, c.StoreID, c.Day, c.Slot, c.At, c.Due, c.Room, c.Employee, c.UserID).Scan(&id)
	}
	if err != nil {
		return personnelError(err)
	}
	units, values, states, reported := []int64{}, []sql.NullFloat64{}, []string{}, []bool{}
	for _, r := range c.Readings {
		v := sql.NullFloat64{}
		if r.Value != nil {
			v = sql.NullFloat64{Float64: *r.Value, Valid: true}
		}
		units, values, states, reported = append(units, r.UnitID), append(values, v), append(states, r.State), append(reported, r.Reported)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO temperature_readings(check_id,unit_id,taken_at,value,state,reported)
 SELECT $1,v.* FROM (SELECT unnest($2::int[]),$3::timestamp,unnest($4::numeric[]),unnest($5::text[]),unnest($6::boolean[])) v`,
		id, pq.Array(units), c.At, pq.Array(values), pq.Array(states), pq.Array(reported)); err != nil {
		return personnelError(err)
	}
	for _, q := range c.Requests {
		if err = saveEquipmentRequest(ctx, tx, q); err != nil {
			return err
		}
	}
	return personnelError(tx.Commit())
}
