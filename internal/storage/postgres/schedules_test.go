package postgres

import (
	"context"
	"testing"
	"time"

	"rms/internal/domain/models"
	"rms/internal/services"
	"rms/internal/services/schedule"
)

// The schedule: the rule of a seller, the days changed by hand, the marks of the badge, the timesheet corrected and handed over.
func TestSchedules(t *testing.T) {
	x := newEquipmentTest(t)
	ctx := context.Background()
	s := schedule.New(x.s, x.executors, "UTC").WithClock(func() time.Time { return time.Date(2026, 12, 14, 10, 20, 0, 0, time.UTC) })
	store, other := x.stores[0], x.stores[1]
	month := func() models.Schedule {
		t.Helper()
		v, err := s.Period(ctx, "2026-12-01", "2026-12-31")
		x.ok(err)
		return v
	}
	_, err := s.AddPerson(ctx, models.SchedulePersonInput{Name: "Анна", StoreID: store, Rule: "man"})
	x.is(err, services.ErrInvalid)
	id, err := s.AddPerson(ctx, models.SchedulePersonInput{Name: "Анна Смирнова", StoreID: store, Post: "Стажёр", Phone: "+7 900", Rule: "c", RuleFrom: "2026-12-10"})
	x.ok(err)
	v := month()
	if len(v.Stores) != 3 || v.Stores[0].Hours == nil || len(v.People) != 1 || v.Now != "2026-12-14T10:20" {
		t.Fatalf("the schedule %+v", v)
	}
	if p := v.People[0]; p.ID != id || p.Rule != "c" || p.RuleFrom != "2026-12-10" || p.Post != "Стажёр" || p.StoreID != store || len(p.Barcode) != 10 {
		t.Fatalf("the person %+v", p)
	}

	// The days by hand: another store, an absence, a day off; back to the rule.
	for _, bad := range []models.WorkShift{{ExecutorID: id, Day: "2026-12-15", StoreID: store, Absence: "sick"}, {ExecutorID: id, Day: "2026-12-15", Absence: "x"}, {ExecutorID: id, Day: "2029-12-15"}, {ExecutorID: id, Day: "2026-12-15", StoreID: "x"}} {
		x.is(s.SetShifts(ctx, []models.WorkShift{bad}, x.user), services.ErrInvalid)
	}
	x.is(s.SetShifts(ctx, []models.WorkShift{{ExecutorID: 9999, Day: "2026-12-15"}}, x.user), services.ErrConflict)
	x.ok(s.SetShifts(ctx, []models.WorkShift{{ExecutorID: id, Day: "2026-12-15", StoreID: other}, {ExecutorID: id, Day: "2026-12-16", Absence: "sick"}, {ExecutorID: id, Day: "2026-12-14"}}, x.user))
	x.ok(s.SetShifts(ctx, []models.WorkShift{{ExecutorID: id, Day: "2026-12-14", Rule: true}, {ExecutorID: id, Day: "2026-12-15", Absence: "vacation"}}, x.user))
	if v = month(); len(v.Shifts) != 2 || v.Shifts[0].Absence != "vacation" || v.Shifts[0].StoreID != "" || v.Shifts[1].Absence != "sick" {
		t.Fatalf("the shifts %+v", v.Shifts)
	}

	// Another rule from today: the days worked by the old one (10, 11 of December) stay.
	x.ok(s.SavePerson(ctx, id, models.SchedulePersonInput{Rule: "wd", RuleFrom: "2026-12-14", ShiftFrom: "09:00", ShiftTo: "18:00"}))
	x.is(s.SavePerson(ctx, id, models.SchedulePersonInput{Rule: "wd", RuleFrom: "2026-12-14", ShiftFrom: "19:00", ShiftTo: "18:00"}), services.ErrInvalid)
	x.is(s.SavePerson(ctx, id, models.SchedulePersonInput{Rule: "c"}), services.ErrInvalid)
	if v = month(); len(v.Shifts) != 4 || v.Shifts[0].Day != "2026-12-10" || v.Shifts[1].Day != "2026-12-11" || v.Shifts[1].StoreID != store || v.People[0].ShiftFrom != "09:00" {
		t.Fatalf("the past of the old rule %+v %+v", v.Shifts, v.People)
	}

	// The marks: in, out by hand, out by the end of the day, the last action.
	x.exec(`INSERT INTO seller_events(store_id,seller_id,seller_name,user_id,kind,at) SELECT id,'c-1','Анна Смирнова',u,k,a::timestamp FROM stores,
 (VALUES(1,'in','2026-12-10 09:55'),(1,'out','2026-12-10 14:00'),(1,'in','2026-12-10 15:00'),(1,'out','2026-12-10 22:01'),(1,'in','2026-12-11 10:20'),(NULL,'out','2026-12-11 21:40')) v(u,k,a) WHERE name='01_Тверская'`)
	x.exec(`INSERT INTO seller_activity(store_id,seller_id,seller_name,day,last_at) SELECT id,'c-1','Анна Смирнова','2026-12-11','2026-12-11 21:40' FROM stores WHERE name='01_Тверская'`)
	x.exec("UPDATE executors SET seller_id='c-1'")
	v = month()
	if len(v.Marks) != 2 || v.Marks[0] != (models.WorkMark{ExecutorID: id, Day: "2026-12-10", StoreID: store, In: "09:55", Out: "22:01"}) ||
		v.Marks[1] != (models.WorkMark{ExecutorID: id, Day: "2026-12-11", StoreID: store, In: "10:20", Out: "21:40", Auto: true, Last: "21:40"}) {
		t.Fatalf("the marks %+v", v.Marks)
	}

	// The timesheet: a past day only, the hours of a day worked, the reason of an unexplained absence.
	for _, bad := range []models.TimesheetDay{{Day: "2026-12-14", Code: "Я", Hours: 8}, {Day: "2026-12-10", Code: "Я"}, {Day: "2026-12-10", Code: "НН"}, {Day: "2026-12-10", Code: "X"}} {
		bad.ExecutorID = id
		x.is(s.SetDay(ctx, bad, x.user), services.ErrInvalid)
	}
	x.ok(s.SetDay(ctx, models.TimesheetDay{ExecutorID: id, Day: "2026-12-10", Code: "Я", Hours: 7.5}, x.user))
	x.ok(s.SetDay(ctx, models.TimesheetDay{ExecutorID: id, Day: "2026-12-11", Code: "Б", Hours: 5, Comment: " справка "}, x.user))
	if v = month(); len(v.Days) != 2 || v.Days[0].Hours != 7.5 || v.Days[1].Hours != 0 || v.Days[1].Comment != "справка" || v.Days[1].User == "" {
		t.Fatalf("the timesheet %+v", v.Days)
	}
	x.ok(s.ResetDay(ctx, id, "2026-12-10"))
	export := models.TimesheetExportInput{From: "2026-12-01", To: "2026-12-13"}
	export.Stores = append(export.Stores, struct {
		StoreID string `json:"store_id"`
		Sig     string `json:"sig"`
	}{store, "a1"})
	x.ok(s.Export(ctx, export, x.user))
	export.Stores[0].Sig = "a2"
	x.ok(s.Export(ctx, export, x.user))
	if v = month(); len(v.Days) != 1 || len(v.Exports) != 1 || v.Exports[0].Sig != "a2" || v.Exports[0].To != "2026-12-13" {
		t.Fatalf("handed over %+v", v.Exports)
	}
	export.To = "2026-12-14"
	x.is(s.Export(ctx, export, x.user), services.ErrInvalid)
	_, err = s.Period(ctx, "2026-01-01", "2026-12-31")
	x.is(err, services.ErrInvalid)
}
