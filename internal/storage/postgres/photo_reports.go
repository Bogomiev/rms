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

// photoTask is true for a task (t with its type tt) of «Фотоотчёт» started on the day $1.
const photoTask = "tt.service='photo_report' AND t.status<>'cancelled' AND t.start>=$1::date AND t.start<$1::date+1"

// PhotoStores lists the open stores (store "" — all of them) with the hour they open on the day.
func (s *Storage) PhotoStores(ctx context.Context, day, store string) ([]models.PhotoStore, error) {
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return nil, storage.ErrInvalid
	}
	weekday := (int(date.Weekday()) + 6) % 7
	rows, err := s.db.QueryContext(ctx, `SELECT s.id::text,s.name,s.address,COALESCE(u.name,''),COALESCE(o.name,''),
 COALESCE(CASE WHEN sd.day IS NULL THEN s.hours->$3::int->>0 ELSE to_char(sd.opens,'HH24:MI') END,''),
 CASE WHEN sd.day IS NOT NULL THEN NOT sd.is_open ELSE COALESCE(jsonb_typeof(s.hours->$3::int)='null',false) END
 FROM stores s LEFT JOIN users u ON u.id=s.tu_user_id LEFT JOIN store_owners o ON o.id=s.owner_id LEFT JOIN store_special_days sd ON sd.store_id=s.id AND sd.day=$1::date
 WHERE NOT `+closedStore("s")+` AND s.status<>'arch' AND ($2='' OR s.id=NULLIF($2,'')::uuid) ORDER BY NULLIF(substring(s.name from '^[0-9]+'),'')::bigint NULLS LAST,s.name`, day, store, weekday)
	if err != nil {
		return nil, personnelError(err)
	}
	defer rows.Close()
	out := []models.PhotoStore{}
	for rows.Next() {
		var v models.PhotoStore
		if err = rows.Scan(&v.ID, &v.Name, &v.Address, &v.TU, &v.Owner, &v.Opens, &v.DayOff); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// PhotoUnits lists the equipment to shoot (the trade equipment and the furniture), store "" — of all the stores.
func (s *Storage) PhotoUnits(ctx context.Context, store string) ([]models.PhotoUnit, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.id,e.store_id::text,t.name,e.no,count(*) OVER (PARTITION BY e.store_id,e.type_id),e.name,e.place,t.frames,t.orient,t.dist_from::float8,t.dist_to::float8,t.hint
 FROM store_equipment e JOIN equipment_types t ON t.id=e.type_id WHERE t.kind IN ('trade','furniture') AND ($1='' OR e.store_id=NULLIF($1,'')::uuid) ORDER BY e.store_id,t.id,e.no`, store)
	if err != nil {
		return nil, personnelError(err)
	}
	defer rows.Close()
	out := []models.PhotoUnit{}
	for rows.Next() {
		var v models.PhotoUnit
		if err = rows.Scan(&v.ID, &v.StoreID, &v.Type, &v.No, &v.Same, &v.Name, &v.Place, &v.Frames, &v.Orient, &v.DistFrom, &v.DistTo, &v.Hint); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// PhotoAreas lists the areas in the order they were added.
func (s *Storage) PhotoAreas(ctx context.Context) ([]models.PhotoArea, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,frames,sample,orient,dist_from::float8,dist_to::float8,hint FROM photo_areas ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.PhotoArea{}
	for rows.Next() {
		var v models.PhotoArea
		if err = rows.Scan(&v.ID, &v.Name, &v.Frames, &v.Sample, &v.Orient, &v.DistFrom, &v.DistTo, &v.Hint); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// PhotoAreaStores lists the areas set at the stores, store "" — at all of them.
func (s *Storage) PhotoAreaStores(ctx context.Context, store string) ([]models.PhotoAreaStore, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT area_id,store_id::text,is_on,comment FROM photo_area_stores WHERE $1='' OR store_id=NULLIF($1,'')::uuid ORDER BY area_id,store_id", store)
	if err != nil {
		return nil, personnelError(err)
	}
	defer rows.Close()
	out := []models.PhotoAreaStore{}
	for rows.Next() {
		var v models.PhotoAreaStore
		if err = rows.Scan(&v.AreaID, &v.StoreID, &v.On, &v.Comment); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SavePhotoArea adds an area (id 0) or changes it; with the stores given — exactly they shoot it.
func (s *Storage) SavePhotoArea(ctx context.Context, id int64, in models.PhotoAreaInput, user int64) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if id == 0 {
		err = tx.QueryRowContext(ctx, "INSERT INTO photo_areas(name,frames,orient,dist_from,dist_to,hint,updated_by) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id",
			in.Name, in.Frames, in.Orient, in.DistFrom, in.DistTo, in.Hint, user).Scan(&id)
	} else {
		err = affected(tx.ExecContext(ctx, "UPDATE photo_areas SET name=$2,frames=$3,orient=$4,dist_from=$5,dist_to=$6,hint=$7,updated_by=$8,updated_at=CURRENT_TIMESTAMP WHERE id=$1",
			id, in.Name, in.Frames, in.Orient, in.DistFrom, in.DistTo, in.Hint, user))
	}
	if err != nil {
		return 0, personnelError(err)
	}
	if in.StoreIDs != nil {
		if _, err = tx.ExecContext(ctx, "UPDATE photo_area_stores SET is_on=false WHERE area_id=$1 AND is_on AND NOT store_id=ANY($2::uuid[])", id, pq.Array(*in.StoreIDs)); err != nil {
			return 0, personnelError(err)
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO photo_area_stores(area_id,store_id,is_on) SELECT $1,id,true FROM stores WHERE id=ANY($2::uuid[])
 ON CONFLICT (area_id,store_id) DO UPDATE SET is_on=true`, id, pq.Array(*in.StoreIDs)); err != nil {
			return 0, personnelError(err)
		}
	}
	return id, personnelError(tx.Commit())
}

// DeletePhotoArea deletes an area with its settings; the reports sent keep it.
func (s *Storage) DeletePhotoArea(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM photo_areas WHERE id=$1", id))
}

// SetPhotoAreaStores switches the areas at the stores and keeps the comments; what is nil stays.
func (s *Storage) SetPhotoAreaStores(ctx context.Context, list []models.PhotoAreaStore) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, v := range list {
		if _, err = tx.ExecContext(ctx, `INSERT INTO photo_area_stores(area_id,store_id,is_on,comment) VALUES($1,$2::uuid,COALESCE($3,false),COALESCE($4,''))
 ON CONFLICT (area_id,store_id) DO UPDATE SET is_on=COALESCE($3,photo_area_stores.is_on),comment=COALESCE($4,photo_area_stores.comment)`, v.AreaID, v.StoreID, v.On, v.Comment); err != nil {
			return personnelError(err)
		}
	}
	return personnelError(tx.Commit())
}

// PhotoTaskStores are the stores given «Фотоотчёт» on the day (store "" — all of them).
func (s *Storage) PhotoTaskStores(ctx context.Context, day, store string) ([]string, error) {
	return s.texts(ctx, "SELECT DISTINCT t.store_id::text FROM tasks t JOIN task_types tt ON tt.id=t.type_id WHERE "+photoTask+" AND ($2='' OR t.store_id=NULLIF($2,'')::uuid)", day, store)
}

// PhotoDays are the days of «Фотоотчёт» since the day, the last first.
func (s *Storage) PhotoDays(ctx context.Context, since, till string) ([]string, error) {
	return s.texts(ctx, `SELECT to_char(day,'YYYY-MM-DD') FROM (SELECT t.start::date AS day FROM tasks t JOIN task_types tt ON tt.id=t.type_id
 WHERE tt.service='photo_report' AND t.status<>'cancelled' AND t.start>=$1::date AND t.start<$2::date+1 UNION SELECT day FROM photo_reports WHERE status<>'draft' AND day BETWEEN $1::date AND $2::date) d ORDER BY day DESC`, since, till)
}

func (s *Storage) texts(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, personnelError(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err = rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// EnsurePhotoReport makes the report of a store and a day when there is none.
func (s *Storage) EnsurePhotoReport(ctx context.Context, store, day, due string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO photo_reports(store_id,day,due,task_id) SELECT $2::uuid,$1::date,$3::timestamp,
 (SELECT min(t.id) FROM tasks t JOIN task_types tt ON tt.id=t.type_id WHERE `+photoTask+` AND t.store_id=$2::uuid) ON CONFLICT (store_id,day) DO NOTHING`, day, store, due)
	return personnelError(err)
}

func photoStamp(column string) string {
	return "COALESCE(to_char(" + column + `,'YYYY-MM-DD"T"HH24:MI'),'')`
}

var photoReportColumns = "p.id,p.store_id::text,to_char(p.day,'YYYY-MM-DD'),p.status," + photoStamp("p.due") + ",p.round,p.items,p.remarks,p.skipped,p.late,p.employee," +
	photoStamp("p.sent_at") + "," + photoStamp("p.redone_at") + "," + photoStamp("p.retake_at") + ",COALESCE(u.name,''),COALESCE(p.checked_by,0)," + photoStamp("p.checked_at")

type rowsQuery interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func photoReports(ctx context.Context, db rowsQuery, where string, args ...any) ([]models.PhotoReport, error) {
	rows, err := db.QueryContext(ctx, "SELECT "+photoReportColumns+" FROM photo_reports p LEFT JOIN users u ON u.id=p.checked_by WHERE "+where, args...)
	if err != nil {
		return nil, personnelError(err)
	}
	defer rows.Close()
	out, ids, index := []models.PhotoReport{}, []int64{}, map[int64]int{}
	for rows.Next() {
		v := models.PhotoReport{Items: []models.PhotoItem{}, Shots: []models.PhotoShot{}, Remarks: []models.PhotoRemark{}, Skipped: map[string]string{}}
		var items, remarks, skipped, late []byte
		if err = rows.Scan(&v.ID, &v.StoreID, &v.Day, &v.Status, &v.Due, &v.Round, &items, &remarks, &skipped, &late, &v.Employee, &v.SentAt, &v.RedoneAt, &v.RetakeAt,
			&v.CheckedBy, &v.CheckedByID, &v.CheckedAt); err != nil {
			return nil, err
		}
		for _, part := range []struct {
			raw  []byte
			into any
		}{{items, &v.Items}, {remarks, &v.Remarks}, {skipped, &v.Skipped}, {late, &v.Late}} {
			if len(part.raw) == 0 {
				continue
			}
			if err = json.Unmarshal(part.raw, part.into); err != nil {
				return nil, fmt.Errorf("photo report %d: %w", v.ID, err)
			}
		}
		index[v.ID] = len(out)
		out, ids = append(out, v), append(ids, v.ID)
	}
	if err = rows.Err(); err != nil || len(out) == 0 {
		return out, err
	}
	shots, err := db.QueryContext(ctx, "SELECT report_id,id::text,object,frame,round,note,"+photoStamp("taken_at")+",s3_key,content_type,size FROM photo_report_shots WHERE report_id=ANY($1::bigint[]) ORDER BY report_id,object,frame,round", pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer shots.Close()
	for shots.Next() {
		var report int64
		var v models.PhotoShot
		if err = shots.Scan(&report, &v.ID, &v.Object, &v.Frame, &v.Round, &v.Note, &v.TakenAt, &v.Key, &v.ContentType, &v.Size); err != nil {
			return nil, err
		}
		r := &out[index[report]]
		r.Shots = append(r.Shots, v)
	}
	return out, shots.Err()
}

// PhotoReportsOf lists the reports of the day.
func (s *Storage) PhotoReportsOf(ctx context.Context, day string) ([]models.PhotoReport, error) {
	return photoReports(ctx, s.db, "p.day=$1::date ORDER BY p.id", day)
}

// PhotoReport is the report by its id.
func (s *Storage) PhotoReport(ctx context.Context, id int64) (models.PhotoReport, error) {
	list, err := photoReports(ctx, s.db, "p.id=$1", id)
	if err == nil && len(list) == 0 {
		err = storage.ErrNotFound
	}
	if err != nil {
		return models.PhotoReport{}, err
	}
	return list[0], nil
}

// StorePhotoReports are the report of the day of a store and its reports to take again since the day given.
func (s *Storage) StorePhotoReports(ctx context.Context, store, day, since string) ([]models.PhotoReport, error) {
	return photoReports(ctx, s.db, "p.store_id=$1::uuid AND (p.day=$2::date OR p.status='retake' AND p.day>=$3::date) ORDER BY p.day DESC", store, day, since)
}

// EarlierPhotoReports are the last reports sent by a store before the day.
func (s *Storage) EarlierPhotoReports(ctx context.Context, store, day string, limit int) ([]models.PhotoReport, error) {
	return photoReports(ctx, s.db, "p.store_id=$1::uuid AND p.day<$2::date AND p.status<>'draft' ORDER BY p.day DESC LIMIT $3", store, day, limit)
}

func jsonOrNull(v any, empty bool) (any, error) {
	if empty {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	return string(raw), err
}

// UpdatePhotoReport changes a report under a lock. The first sending of it completes the task of the store and the day.
func (s *Storage) UpdatePhotoReport(ctx context.Context, id, user int64, change func(*models.PhotoReport) error) (models.PhotoReport, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return models.PhotoReport{}, err
	}
	defer tx.Rollback()
	list, err := photoReports(ctx, tx, "p.id=$1 FOR UPDATE OF p", id)
	if err != nil {
		return models.PhotoReport{}, err
	}
	if len(list) == 0 {
		return models.PhotoReport{}, storage.ErrNotFound
	}
	v := list[0]
	was := v.Status
	if err = change(&v); err != nil {
		return v, err
	}
	items, e1 := jsonOrNull(v.Items, v.Status == models.PhotoDraft)
	remarks, e2 := jsonOrNull(v.Remarks, false)
	skipped, e3 := jsonOrNull(v.Skipped, false)
	late, e4 := jsonOrNull(v.Late, v.Late == nil)
	for _, e := range []error{e1, e2, e3, e4} {
		if e != nil {
			return v, e
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE photo_reports SET status=$2,round=$3,items=$4::jsonb,remarks=$5::jsonb,skipped=$6::jsonb,late=$7::jsonb,employee=$8,
 sent_at=NULLIF($9,'')::timestamp,redone_at=NULLIF($10,'')::timestamp,retake_at=NULLIF($11,'')::timestamp,checked_by=NULLIF($12::bigint,0),checked_at=NULLIF($13,'')::timestamp WHERE id=$1`,
		id, v.Status, v.Round, items, remarks, skipped, late, v.Employee, v.SentAt, v.RedoneAt, v.RetakeAt, v.CheckedByID, v.CheckedAt); err != nil {
		return v, personnelError(err)
	}
	if was == models.PhotoDraft && v.Status == models.PhotoSent {
		if _, err = tx.ExecContext(ctx, `WITH done AS (UPDATE tasks SET status='completed' WHERE id IN (SELECT t.id FROM tasks t JOIN task_types tt ON tt.id=t.type_id
  WHERE `+photoTask+` AND t.store_id=$2::uuid AND t.status IN ('new','in_progress')) RETURNING id)
 INSERT INTO task_status_history(period,task_id,user_id,status) SELECT clock_timestamp(),id,$3,'completed' FROM done`, v.Day, v.StoreID, user); err != nil {
			return v, personnelError(err)
		}
	}
	return v, personnelError(tx.Commit())
}

// AddPhotoShot keeps a photo stored in S3 when the report takes it (allow, under a lock); a photo of the same frame and round is
// replaced.
func (s *Storage) AddPhotoShot(ctx context.Context, report int64, v models.PhotoShot, user int64, allow func(models.PhotoReport) error) error {
	return s.photoShots(ctx, report, allow, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM photo_report_shots WHERE report_id=$1 AND object=$2 AND frame=$3 AND round=(SELECT round FROM photo_reports WHERE id=$1)", report, v.Object, v.Frame); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO photo_report_shots(id,report_id,object,frame,round,s3_key,content_type,size,note,taken_at,created_by)
 SELECT $1::uuid,id,$3,$4,round,$5,$6,$7,$8,$9::timestamp,$10 FROM photo_reports WHERE id=$2`, v.ID, report, v.Object, v.Frame, v.Key, v.ContentType, v.Size, v.Note, v.TakenAt, user)
		return err
	})
}

// DeletePhotoShot takes a photo back when the report allows it.
func (s *Storage) DeletePhotoShot(ctx context.Context, report int64, shot string, allow func(models.PhotoReport) error) error {
	return s.photoShots(ctx, report, allow, func(tx *sql.Tx) error {
		return affected(tx.ExecContext(ctx, "DELETE FROM photo_report_shots WHERE id=$2::uuid AND report_id=$1 AND round=(SELECT round FROM photo_reports WHERE id=$1)", report, shot))
	})
}

func (s *Storage) photoShots(ctx context.Context, report int64, allow func(models.PhotoReport) error, step func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	list, err := photoReports(ctx, tx, "p.id=$1 FOR UPDATE OF p", report)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return storage.ErrNotFound
	}
	if err = allow(list[0]); err != nil {
		return err
	}
	if err = step(tx); err != nil {
		return personnelError(err)
	}
	return personnelError(tx.Commit())
}

// PhotoShot is a photo by its id.
func (s *Storage) PhotoShot(ctx context.Context, id string) (models.PhotoShot, error) {
	var v models.PhotoShot
	err := s.db.QueryRowContext(ctx, "SELECT id::text,s3_key,content_type,size FROM photo_report_shots WHERE id=$1::uuid", id).Scan(&v.ID, &v.Key, &v.ContentType, &v.Size)
	return v, personnelError(err)
}
