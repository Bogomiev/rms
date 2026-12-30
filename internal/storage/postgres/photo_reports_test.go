package postgres

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"rms/internal/domain/models"
	"rms/internal/services"
	"rms/internal/services/photoreport"
	"rms/internal/storage"
)

// memoryObjects is the S3 of the tests.
type memoryObjects map[string][]byte

func (m memoryObjects) Ensure(_ context.Context, key string, body []byte) error {
	m[key] = body
	return nil
}
func (m memoryObjects) Open(_ context.Context, key string) (io.ReadCloser, error) {
	if body, ok := m[key]; ok {
		return io.NopCloser(bytes.NewReader(body)), nil
	}
	return nil, storage.ErrNotFound
}

// A report of a store from the task to the acceptance: what is to be shot, the photos, the reasons, the retake.
func TestPhotoReports(t *testing.T) {
	x := newEquipmentTest(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 14, 10, 20, 0, 0, time.UTC)
	objects := memoryObjects{}
	s := photoreport.New(x.s, objects, "UTC").WithClock(func() time.Time { return now })
	store := x.stores[0]
	jpeg := append([]byte{0xff, 0xd8, 0xff, 0xe0}, []byte("photo")...)
	// The areas: only «Прикассовая зона» and «Общий обзор зала» at this store.
	x.exec("UPDATE equipment_types SET frames=2 WHERE name='Холодильный шкаф'")
	c, err := s.Config(ctx)
	x.ok(err)
	if len(c.Areas) != 8 || len(c.Stores) != 3 || len(c.Stores[0].On) != 0 || len(c.Stores[0].Equipment) == 0 {
		t.Fatalf("the settings %+v", c)
	}
	on, comment := true, " вход со двора "
	cash, hall := c.Areas[0].ID, c.Areas[1].ID
	x.ok(s.SetStores(ctx, []models.PhotoAreaStore{{AreaID: cash, StoreID: store, On: &on}, {AreaID: hall, StoreID: store, On: &on, Comment: &comment}}))
	x.is(s.SetStores(ctx, []models.PhotoAreaStore{{AreaID: cash, StoreID: store}}), services.ErrInvalid)

	// No task — nothing to do; the task of the day opens the report.
	view, err := s.Store(ctx, store)
	x.ok(err)
	if len(view.Reports) != 0 {
		t.Fatalf("a report without the task %+v", view)
	}
	x.exec("INSERT INTO tasks(type_id,store_id,start) SELECT tt.id,s.id,'2026-12-14 08:00' FROM task_types tt,stores s WHERE tt.service='photo_report' AND s.name IN ('01_Тверская','02_Арбат')")
	view, err = s.Store(ctx, store)
	x.ok(err)
	if len(view.Reports) != 1 || view.Reports[0].Status != "draft" || view.Reports[0].Due != "2026-12-14T12:00" {
		t.Fatalf("the report %+v", view)
	}
	r := view.Reports[0]
	units := len(c.Stores[0].Equipment)
	if len(r.Items) != units+2 || r.Items[units+1].Comment != "вход со двора" || len(r.Items[units+1].Frames) != 2 || r.Items[units+1].Group != "a" {
		t.Fatalf("what to shoot %+v", r.Items)
	}
	fridge := r.Items[0]
	if fridge.Sample != "hs" || fridge.Orient != "v" || *fridge.DistFrom != 1.5 || fridge.Frames[1] != "Правая сторона" {
		t.Fatalf("the fridge %+v", fridge)
	}

	add := func(object string, frame int, note string) error {
		_, err := s.AddShot(ctx, r.ID, models.PhotoShotInput{Object: object, Frame: frame, Note: note, Content: jpeg}, x.user)
		return err
	}
	for _, item := range r.Items[:len(r.Items)-1] {
		for frame := range item.Frames {
			x.ok(add(item.ID, frame, ""))
		}
	}
	x.ok(add(fridge.ID, 0, "")) // again: the photo before is replaced
	x.ok(add(models.PhotoProblem, 0, "Протечка на потолке"))
	x.is(add(models.PhotoProblem, 1, ""), services.ErrInvalid)
	x.is(add("e999999", 0, ""), services.ErrInvalid)
	_, err = s.AddShot(ctx, r.ID, models.PhotoShotInput{Object: fridge.ID, Content: []byte("text")}, x.user)
	x.is(err, services.ErrInvalid)
	_, err = s.Late(ctx, r.ID, models.PhotoLate{Reason: "Много покупателей", Till: "16:00"}, x.user)
	x.ok(err)
	// The hall is not shot yet: nothing is sent till there is a reason.
	_, err = s.Send(ctx, r.ID, "Анна К.", x.user)
	x.is(err, services.ErrInvalid)
	last := r.Items[len(r.Items)-1]
	_, err = s.Skip(ctx, r.ID, last.ID, "Идёт ремонт", x.user)
	x.ok(err)
	day, err := s.Day(ctx, "")
	x.ok(err)
	if len(day.Rows) != 2 || day.Rows[0].Ready != len(r.Items) || day.Rows[0].Late.Till != "16:00" || day.Rows[1].ID != 0 || day.Rows[1].Objects != 1 || day.Days[0] != "2026-12-14" {
		t.Fatalf("the day %+v", day)
	}
	now = now.Add(2 * time.Hour)
	r, err = s.Send(ctx, r.ID, " Анна К. ", x.user)
	x.ok(err)
	if r.Status != "sent" || r.SentAt != "2026-12-14T12:20" || r.Employee != "Анна К." || len(r.Items) != units+2 {
		t.Fatalf("sent %+v", r)
	}
	var status string
	var steps int
	x.ok(x.s.db.QueryRow("SELECT t.status,(SELECT count(*) FROM task_status_history WHERE task_id=t.id) FROM tasks t WHERE store_id=$1", store).Scan(&status, &steps))
	if status != "completed" || steps != 1 {
		t.Fatalf("the task %s %d", status, steps)
	}
	x.is(add(fridge.ID, 0, ""), services.ErrConflict)

	// Take again the second photo of the fridge and one more of the cash zone.
	again := models.PhotoCheck{Remarks: []models.PhotoRemark{{Object: fridge.ID, Frame: 1, Text: "Снято сбоку"}, {Object: r.Items[units].ID, Extra: true, Text: "Крупно ценники"}}}
	_, err = s.Check(ctx, r.ID, models.PhotoCheck{Accept: true, Remarks: again.Remarks}, x.user)
	x.is(err, services.ErrInvalid)
	_, err = s.Check(ctx, r.ID, models.PhotoCheck{Remarks: []models.PhotoRemark{{Object: last.ID, Frame: 0, Text: "нет фото"}}}, x.user)
	x.is(err, services.ErrInvalid)
	v, err := s.Check(ctx, r.ID, again, x.user)
	x.ok(err)
	if v.Status != "retake" || v.Round != 1 || len(v.Remarks) != 2 || v.Remarks[1].Frame != 1 || v.CheckedBy == "" {
		t.Fatalf("to take again %+v", v)
	}
	now = now.Add(24 * time.Hour)
	view, err = s.Store(ctx, store)
	x.ok(err)
	if len(view.Reports) != 1 || view.Reports[0].Status != "retake" {
		t.Fatalf("the next day %+v", view)
	}
	x.is(add(fridge.ID, 0, ""), services.ErrInvalid)
	x.ok(add(fridge.ID, 1, ""))
	_, err = s.Send(ctx, r.ID, "Анна К.", x.user)
	x.is(err, services.ErrInvalid)
	x.ok(add(r.Items[units].ID, 1, ""))
	r, err = s.Send(ctx, r.ID, "Анна К.", x.user)
	x.ok(err)
	if r.Status != "sent" || r.SentAt != "2026-12-14T12:20" || r.RedoneAt != "2026-12-15T12:20" {
		t.Fatalf("taken again %+v", r)
	}
	v, err = s.Check(ctx, r.ID, models.PhotoCheck{Accept: true}, x.user)
	x.ok(err)
	if v.Status != "ok" {
		t.Fatalf("accepted %+v", v)
	}
	v, err = s.Check(ctx, r.ID, models.PhotoCheck{Reopen: true}, x.user)
	x.ok(err)
	if v.Status != "sent" || v.CheckedBy != "" {
		t.Fatalf("to check once more %+v", v)
	}
	_, err = s.Check(ctx, r.ID, models.PhotoCheck{Reopen: true}, x.user)
	x.is(err, services.ErrConflict)
	_, err = s.Check(ctx, r.ID, models.PhotoCheck{Accept: true}, x.user)
	x.ok(err)
	kind, body, err := s.Photo(ctx, v.Shots[0].ID, true) // not a picture to shrink: as it is
	x.ok(err)
	raw, _ := io.ReadAll(body)
	if kind != "image/jpeg" || !bytes.Equal(raw, jpeg) {
		t.Fatalf("the photo %s %q", kind, raw)
	}

	// The next report: the photos before are of the same objects; an area changed or deleted does not change the report sent.
	from, to := 1.0, 2.5
	_, err = s.SaveArea(ctx, cash, models.PhotoAreaInput{Name: "Касса", Frames: 3, PhotoRule: models.PhotoRule{Orient: "h", DistFrom: &from, DistTo: &to}}, x.user)
	x.ok(err)
	_, err = s.SaveArea(ctx, 0, models.PhotoAreaInput{Name: "касса", Frames: 1}, x.user)
	x.is(err, services.ErrConflict)
	added, err := s.SaveArea(ctx, 0, models.PhotoAreaInput{Name: "Склад", Frames: 1, StoreIDs: &[]string{store}}, x.user)
	x.ok(err)
	x.ok(s.DeleteArea(ctx, hall))
	x.is(s.DeleteArea(ctx, hall), services.ErrNotFound)
	x.exec("INSERT INTO tasks(type_id,store_id,start) SELECT tt.id,s.id,'2026-12-15 08:00' FROM task_types tt,stores s WHERE tt.service='photo_report' AND s.name='01_Тверская'")
	view, err = s.Store(ctx, store)
	x.ok(err)
	if n := view.Reports[0]; len(n.Items) != units+2 || n.Items[units].Name != "Касса" || len(n.Items[units].Frames) != 3 || n.Items[units+1].Name != "Склад" || added == 0 {
		t.Fatalf("the next report %+v", n.Items)
	}
	v, err = s.Report(ctx, view.Reports[0].ID)
	x.ok(err)
	remarked := 0
	for _, p := range v.Previous {
		if p.Remark != "" {
			remarked++
		}
	}
	if len(v.Previous) == 0 || v.Previous[0].Day != "2026-12-14" || remarked != 0 {
		t.Fatalf("the photos before %+v", v.Previous)
	}
	v, err = s.Report(ctx, r.ID)
	x.ok(err)
	if len(v.Items) != units+2 || v.Items[units].Name != "Прикассовая зона" {
		t.Fatalf("the report sent has changed %+v", v.Items)
	}
}
