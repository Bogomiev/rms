package postgres

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/lib/pq"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

// «Заявки» of the equipment: the requests with their history, the contractors, the technicians (migration 061).

const serviceStoreColumns = `s.id::text,s.code,s.name,s.address,s.region_id,COALESCE(rg.name,''),COALESCE(tu.name,'')`
const serviceUnitColumns = `e.id,e.type_id,e.no,COALESCE(NULLIF(btrim(e.name),''),m.name),m.name,e.inv_no,e.place,
 CASE WHEN m.temp_set IS NULL THEN t.temp_set ELSE m.temp_set END::float8,CASE WHEN m.temp_set IS NULL THEN t.temp_lo ELSE m.temp_lo END::float8,
 CASE WHEN m.temp_set IS NULL THEN t.temp_hi ELSE m.temp_hi END::float8,CASE WHEN m.temp_set IS NULL THEN t.alarm_lo ELSE m.alarm_lo END::float8,
 CASE WHEN m.temp_set IS NULL THEN t.alarm_hi ELSE m.alarm_hi END::float8,CASE WHEN m.temp_set IS NULL THEN t.alarm_delay ELSE m.alarm_delay END,
 l.value::float8,COALESCE(l.state,''),`
const serviceUnitTables = ` JOIN stores s ON s.id=e.store_id LEFT JOIN regions rg ON rg.id=s.region_id LEFT JOIN users tu ON tu.id=s.tu_user_id
 JOIN equipment_models m ON m.id=e.model_id JOIN equipment_types t ON t.id=e.type_id`

// serviceScan is what a row of a unit with its store is read into.
type serviceScan struct {
	set, lo, hi sql.NullFloat64
	delay       sql.NullInt64
	alarm       [2]*float64
}

func (v *serviceScan) fields(s *models.ServiceStore, u *models.EquipmentUnit) []any {
	return []any{&s.ID, &s.Code, &s.Name, &s.Address, &s.RegionID, &s.Region, &s.TU, &u.ID, &u.TypeID, &u.No, &u.Name, &u.Model, &u.InvNo, &u.Place,
		&v.set, &v.lo, &v.hi, &v.alarm[0], &v.alarm[1], &v.delay, &u.Value, &u.State, &u.At}
}
func (v *serviceScan) mode() *models.TemperatureMode {
	if !v.set.Valid {
		return nil
	}
	return &models.TemperatureMode{Set: v.set.Float64, Lo: v.lo.Float64, Hi: v.hi.Float64, AlarmLo: v.alarm[0], AlarmHi: v.alarm[1], Delay: int(v.delay.Int64)}
}

// EquipmentRequests lists the requests without their history: the open ones, the oldest first, then the closed ones.
func (s *Storage) EquipmentRequests(ctx context.Context, f models.EquipmentFilter) ([]models.EquipmentRequest, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT q.id,to_char(q.day,'DDMM')||'-'||q.seq,q.status,q.off,`+temperatureStamp("q.opened_at")+`,
 q.technician_id,COALESCE(w.name,''),COALESCE(wt.phone,''),q.contractor_id,COALESCE(c.name,''),COALESCE(c.phone,''),
 `+temperatureStamp("q.visit")+`,COALESCE(to_char(q.due,'YYYY-MM-DD'),''),q.part,`+temperatureStamp("q.repaired_at")+`,`+temperatureStamp("q.closed_at")+`,q.version,
 `+serviceStoreColumns+`,`+serviceUnitColumns+temperatureStamp("l.taken_at")+`
 FROM equipment_requests q JOIN store_equipment e ON e.id=q.unit_id`+serviceUnitTables+`
 LEFT JOIN users w ON w.id=q.technician_id LEFT JOIN technicians wt ON wt.user_id=q.technician_id LEFT JOIN equipment_contractors c ON c.id=q.contractor_id
 LEFT JOIN LATERAL (SELECT value,state,taken_at FROM temperature_readings x WHERE x.unit_id=q.unit_id AND (q.closed_at IS NULL OR x.taken_at<=q.closed_at)
  ORDER BY x.taken_at DESC,x.check_id DESC LIMIT 1) l ON true
 WHERE CASE WHEN $1::bigint>0 THEN q.id=$1 ELSE ($2='' OR q.store_id=NULLIF($2,'')::uuid) AND ($3::bigint=0 OR q.unit_id=$3)
  AND (q.status<>'done' OR q.closed_at>=NULLIF($4,'')::timestamp) END
 ORDER BY q.status='done',q.closed_at DESC,q.opened_at,q.id`, f.ID, f.StoreID, f.UnitID, f.ClosedFrom)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.EquipmentRequest{}
	for rows.Next() {
		q := models.EquipmentRequest{Events: []models.EquipmentEvent{}}
		var v serviceScan
		if err := rows.Scan(append([]any{&q.ID, &q.Number, &q.Status, &q.Off, &q.OpenedAt, &q.TechnicianID, &q.Technician, &q.TechnicianPhone,
			&q.ContractorID, &q.Contractor, &q.ContractorPhone, &q.Visit, &q.Due, &q.Part, &q.RepairedAt, &q.ClosedAt, &q.Version}, v.fields(&q.Store, &q.Unit)...)...); err != nil {
			return nil, err
		}
		q.Unit.Mode = v.mode()
		out = append(out, q)
	}
	return out, rows.Err()
}

// EquipmentUnit is a unit with its store and its last reading.
func (s *Storage) EquipmentUnit(ctx context.Context, id int64) (models.ServiceStore, models.EquipmentUnit, error) {
	var store models.ServiceStore
	var unit models.EquipmentUnit
	var v serviceScan
	err := s.db.QueryRowContext(ctx, `SELECT `+serviceStoreColumns+`,`+serviceUnitColumns+temperatureStamp("l.taken_at")+`
 FROM store_equipment e`+serviceUnitTables+` LEFT JOIN LATERAL (SELECT value,state,taken_at FROM temperature_readings x WHERE x.unit_id=e.id
  ORDER BY x.taken_at DESC,x.check_id DESC LIMIT 1) l ON true WHERE e.id=$1`, id).Scan(v.fields(&store, &unit)...)
	unit.Mode = v.mode()
	return store, unit, personnelError(err)
}

// EquipmentEvents is the history of the requests, in order of time.
func (s *Storage) EquipmentEvents(ctx context.Context, ids []int64) (map[int64][]models.EquipmentEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT request_id,id,`+temperatureStamp("at")+`,text,author FROM equipment_request_events WHERE request_id=ANY($1::bigint[]) ORDER BY id`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]models.EquipmentEvent{}
	for rows.Next() {
		var id int64
		var v models.EquipmentEvent
		if err := rows.Scan(&id, &v.ID, &v.At, &v.Text, &v.Author); err != nil {
			return nil, err
		}
		out[id] = append(out[id], v)
	}
	return out, rows.Err()
}

// saveEquipmentRequest adds a request (ID 0, the next number of the day) or changes it, with its new events. The unit has an
// open request already or the request was changed meanwhile — ErrConflict.
func saveEquipmentRequest(ctx context.Context, tx *sql.Tx, q models.EquipmentRequest) error {
	if q.ID == 0 {
		// The numbers of a day go one by one.
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext('equipment_requests'))"); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `INSERT INTO equipment_requests(day,seq,store_id,unit_id,status,off,opened_at)
 SELECT $1::timestamp::date,COALESCE((SELECT max(seq) FROM equipment_requests WHERE day=$1::timestamp::date),0)+1,$2::uuid,$3,$4,$5,$1::timestamp RETURNING id`,
			q.OpenedAt, q.Store.ID, q.Unit.ID, q.Status, q.Off).Scan(&q.ID); err != nil {
			return personnelError(err)
		}
	} else {
		res, err := tx.ExecContext(ctx, `UPDATE equipment_requests SET status=$3,off=$4,technician_id=$5,contractor_id=$6,visit=NULLIF($7,'')::timestamp,due=NULLIF($8,'')::date,
 part=$9,repaired_at=NULLIF($10,'')::timestamp,closed_at=NULLIF($11,'')::timestamp,version=version+1 WHERE id=$1 AND version=$2`,
			q.ID, q.Version, q.Status, q.Off, q.TechnicianID, q.ContractorID, q.Visit, q.Due, q.Part, q.RepairedAt, q.ClosedAt)
		if err != nil {
			return personnelError(err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return storage.ErrConflict
		}
	}
	for _, e := range q.Events {
		if e.ID != 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO equipment_request_events(request_id,at,text,author,user_id) VALUES($1,$2::timestamp,$3,$4,NULLIF($5::bigint,0))", q.ID, e.At, e.Text, e.Author, e.UserID); err != nil {
			return personnelError(err)
		}
	}
	return nil
}

func (s *Storage) SaveEquipmentRequest(ctx context.Context, q models.EquipmentRequest) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = saveEquipmentRequest(ctx, tx, q); err != nil {
		return err
	}
	return tx.Commit()
}

// EquipmentRequestStores lists the stores a contractor may have.
func (s *Storage) EquipmentRequestStores(ctx context.Context) ([]models.ServiceStore, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+serviceStoreColumns+` FROM stores s LEFT JOIN regions rg ON rg.id=s.region_id LEFT JOIN users tu ON tu.id=s.tu_user_id
 WHERE NOT `+closedStore("s")+` AND s.status<>'arch' ORDER BY s.code,s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.ServiceStore{}
	for rows.Next() {
		var v models.ServiceStore
		if err := rows.Scan(&v.ID, &v.Code, &v.Name, &v.Address, &v.RegionID, &v.Region, &v.TU); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Storage) EquipmentContractors(ctx context.Context) ([]models.EquipmentContractor, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.id,c.name,c.contact,c.phone,c.email,c.days,c.note,c.active,
 ARRAY(SELECT x.store_id::text FROM equipment_contractor_stores x WHERE x.contractor_id=c.id ORDER BY 1) FROM equipment_contractors c ORDER BY c.active DESC,lower(c.name)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.EquipmentContractor{}
	for rows.Next() {
		var v models.EquipmentContractor
		if err := rows.Scan(&v.ID, &v.Name, &v.Contact, &v.Phone, &v.Email, &v.Days, &v.Note, &v.Active, pq.Array(&v.StoreIDs)); err != nil {
			return nil, err
		}
		if v.StoreIDs == nil {
			v.StoreIDs = []string{}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SaveEquipmentContractor adds (id 0) or changes a contractor; its stores leave the contractors they had.
func (s *Storage) SaveEquipmentContractor(ctx context.Context, id int64, in models.EquipmentContractorInput) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	query := `INSERT INTO equipment_contractors(name,contact,phone,email,days,note,active) SELECT $2,$3,$4,$5,$6::smallint,$7,$8::boolean WHERE $1::bigint=0 RETURNING id`
	if id > 0 {
		query = `UPDATE equipment_contractors SET name=$2,contact=$3,phone=$4,email=$5,days=$6,note=$7,active=$8,updated_at=CURRENT_TIMESTAMP WHERE id=$1 RETURNING id`
	}
	if err = tx.QueryRowContext(ctx, query, id, in.Name, in.Contact, in.Phone, in.Email, in.Days, in.Note, in.Active).Scan(&id); err != nil {
		return 0, personnelError(err)
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM equipment_contractor_stores WHERE contractor_id=$1", id); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO equipment_contractor_stores(store_id,contractor_id) SELECT unnest($2::uuid[]),$1
 ON CONFLICT (store_id) DO UPDATE SET contractor_id=EXCLUDED.contractor_id`, id, pq.Array(in.StoreIDs)); err != nil {
		return 0, personnelError(err)
	}
	return id, tx.Commit()
}

// Technicians lists the users whose role opens the page of a technician (user 0 — all of them).
func (s *Storage) Technicians(ctx context.Context, user int64) ([]models.Technician, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT u.id,u.name,COALESCE(t.phone,''),
 ARRAY(SELECT r.id FROM technician_regions x JOIN regions r ON r.id=x.region_id WHERE x.user_id=u.id ORDER BY r.name),
 ARRAY(SELECT r.name FROM technician_regions x JOIN regions r ON r.id=x.region_id WHERE x.user_id=u.id ORDER BY r.name)
 FROM users u LEFT JOIN technicians t ON t.user_id=u.id
 WHERE ($1::bigint=0 OR u.id=$1) AND EXISTS(SELECT 1 FROM position_roles pr JOIN role_apps ra ON ra.role_id=pr.role_id WHERE pr.position_id=u.position AND ra.app=$2)
 ORDER BY lower(u.name),u.id`, user, models.AppEquipmentService)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Technician{}
	for rows.Next() {
		var v models.Technician
		if err := rows.Scan(&v.ID, &v.Name, &v.Phone, pq.Array(&v.RegionIDs), pq.Array(&v.Regions)); err != nil {
			return nil, fmt.Errorf("technician: %w", err)
		}
		if v.RegionIDs == nil {
			v.RegionIDs, v.Regions = []int64{}, []string{}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SaveTechnician keeps the name, the phone and the regions of a technician.
func (s *Storage) SaveTechnician(ctx context.Context, user int64, in models.TechnicianInput) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if in.Name != "" {
		if _, err = tx.ExecContext(ctx, "UPDATE users SET name=$2,updated_at=NOW() WHERE id=$1 AND name<>$2", user, in.Name); err != nil {
			return personnelError(err)
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO technicians(user_id,phone) VALUES($1,$2) ON CONFLICT (user_id) DO UPDATE SET phone=EXCLUDED.phone", user, in.Phone); err != nil {
		return personnelError(err)
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM technician_regions WHERE user_id=$1", user); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO technician_regions(user_id,region_id) SELECT $1,unnest($2::bigint[]) ON CONFLICT DO NOTHING", user, pq.Array(in.RegionIDs)); err != nil {
		return personnelError(err)
	}
	return tx.Commit()
}
