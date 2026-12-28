package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/services"
	"rms/internal/services/temperature"
	"rms/internal/storage"
)

type temperatureTest struct {
	*testing.T
	s       *Storage
	service *temperature.Service
	now     string
	user    int64
	stores  []string
	fridge  int64 // 0…+4, the alarm below −2 and from +6
	freezer int64
}

// Two stores open 10:00–22:00: the first has a fridge, a freezer and a rack, the second has a rack only.
func newTemperatureTest(t *testing.T) *temperatureTest {
	x := &temperatureTest{T: t, s: authTestStorage(t), now: "2026-12-14T10:20"} // a Monday
	x.service = temperature.New(x.s, "UTC").WithClock(func() time.Time {
		v, err := time.Parse("2006-01-02T15:04", x.now)
		if err != nil {
			t.Fatal(err)
		}
		return v
	})
	ctx := context.Background()
	x.ok(x.s.db.QueryRowContext(ctx, "INSERT INTO users(name,user_token,password) VALUES('Магазин 1','shop','x') RETURNING id").Scan(&x.user))
	for i, name := range []string{"01_Тверская", "02_Арбат", "03_Новый", "ЯЯЯ_Закрыт"} {
		st := models.Store{ID: uuid.New(), Code: string(rune('1' + i)), Name: name, PriceType: uuid.New(), PriceTypePromo: uuid.New()}
		_, err := x.s.AddStore(ctx, &st)
		x.ok(err)
		x.stores = append(x.stores, st.ID.String())
	}
	x.exec(`UPDATE stores SET hours='[["10:00","22:00"],["10:00","22:00"],["10:00","22:00"],["10:00","22:00"],["10:00","22:00"],["10:00","22:00"],null]'`)
	add := func(store, kind string) int64 {
		var model int64
		x.ok(x.s.db.QueryRowContext(ctx, "SELECT m.id FROM equipment_models m JOIN equipment_types t ON t.id=m.type_id WHERE t.name=$1 AND m.standard", kind).Scan(&model))
		u, err := x.s.AddStoreEquipment(ctx, models.StoreEquipmentInput{StoreID: store, ModelID: model, Place: "У кассы"})
		x.ok(err)
		return u.ID
	}
	x.fridge, x.freezer = add(x.stores[0], "Холодильный шкаф"), add(x.stores[0], "Морозильный шкаф")
	add(x.stores[0], "Стеллаж пристенный")
	add(x.stores[1], "Стеллаж пристенный")
	x.exec("UPDATE store_equipment SET created_at='2026-12-10'")
	return x
}
func (x *temperatureTest) ok(err error) {
	x.Helper()
	if err != nil {
		x.Fatal(err)
	}
}
func (x *temperatureTest) is(err, want error) {
	x.Helper()
	if !errors.Is(err, want) {
		x.Fatalf("error %v, want %v", err, want)
	}
}
func (x *temperatureTest) exec(query string) {
	x.Helper()
	_, err := x.s.db.Exec(query)
	x.ok(err)
}

func deg(v float64) *float64 { return &v }

// check hands in a slot with the fridge and the freezer (nil — does not work).
func (x *temperatureTest) check(slot string, fridge, freezer *float64, reported bool) (models.TemperatureStoreView, error) {
	in := models.TemperatureInput{StoreID: x.stores[0], Slot: slot, Employee: "Анна К.", Room: deg(21.5), Readings: []models.TemperatureInputValue{
		{UnitID: x.fridge, Value: fridge, Off: fridge == nil, Reported: reported}, {UnitID: x.freezer, Value: freezer, Off: freezer == nil}}}
	return x.service.Save(context.Background(), in, x.user)
}
func (x *temperatureTest) control(unit int64, v *float64, reported bool) (models.TemperatureStoreView, error) {
	return x.service.Save(context.Background(), models.TemperatureInput{StoreID: x.stores[0], Slot: "control", Readings: []models.TemperatureInputValue{{UnitID: unit, Value: v, Off: v == nil, Reported: reported}}}, x.user)
}
func (x *temperatureTest) day(day string) (models.TemperatureDay, map[string]models.TemperatureStore) {
	x.Helper()
	d, err := x.service.Day(context.Background(), day)
	x.ok(err)
	m := map[string]models.TemperatureStore{}
	for _, s := range d.Stores {
		m[s.ID] = s
	}
	return d, m
}

// The checks of a testing store do not begin the measuring of the network; the office sees it even being opened.
func TestTemperatureTesting(t *testing.T) {
	x := newTemperatureTest(t)
	ctx := context.Background()
	x.exec("UPDATE stores SET hours='[[\"10:00\",\"22:00\"],[\"10:00\",\"22:00\"],[\"10:00\",\"22:00\"],[\"10:00\",\"22:00\"],[\"10:00\",\"22:00\"],[\"10:00\",\"22:00\"],[\"10:00\",\"22:00\"]]'")
	x.exec("UPDATE stores SET testing=true,status='opening' WHERE id='" + x.stores[0] + "'")
	if on, err := x.s.StoreTesting(ctx, x.stores[0]); err != nil || !on {
		t.Fatalf("testing %v %v", on, err)
	}
	if on, err := x.s.StoreTesting(ctx, x.stores[1]); err != nil || on {
		t.Fatalf("not testing %v %v", on, err)
	}
	_, err := x.s.StoreTesting(ctx, uuid.NewString())
	x.is(err, storage.ErrNotFound)
	x.now = "2026-12-21T10:30"
	_, err = x.check("morning", deg(2), deg(-20), false)
	x.ok(err)
	d, m := x.day("")
	if _, listed := m[x.stores[0]]; d.Started != "" || !listed {
		t.Fatalf("started %q, listed %v", d.Started, listed)
	}
	// Not testing any more: its check still does not begin the network.
	x.exec("UPDATE stores SET testing=false,status='on'")
	if d, _ = x.day(""); d.Started != "" {
		t.Fatalf("started %q", d.Started)
	}
	_, err = x.service.Save(ctx, models.TemperatureInput{StoreID: x.stores[0], Slot: "control", Readings: []models.TemperatureInputValue{{UnitID: x.fridge, Value: deg(2)}}}, x.user)
	x.ok(err)
	if d, _ = x.day(""); d.Started != "2026-12-21" {
		t.Fatalf("the network has begun %q", d.Started)
	}
}

// A day of a store: the morning check, the control of a unit beyond the alarm threshold till the restart fails, the evening
// check that shows the norm, and what the office sees of it.
func TestTemperatureDay(t *testing.T) {
	x := newTemperatureTest(t)
	ctx := context.Background()

	d, m := x.day("")
	if len(d.Stores) != 3 || d.Started != "" || d.First != "2026-12-01" {
		t.Fatalf("day %+v", d)
	}
	if a := m[x.stores[0]]; a.NA != "" || a.Morning.State != "open" || a.Morning.Due != "11:00" || !a.Morning.Fill || a.Evening.State != "ahead" || a.Evening.From != "21:00" || a.Evening.Due != "22:15" || a.Evening.Fill {
		t.Fatalf("morning %+v", a)
	}
	if m[x.stores[1]].NA != "no_cold" || m[x.stores[2]].NA != "no_units" {
		t.Fatalf("not measured %+v", m)
	}

	// A slot takes all the cooled units, the room and right numbers, at its time and once.
	_, err := x.check("evening", deg(2), deg(-20), false)
	x.is(err, services.ErrConflict)
	_, err = x.check("morning", deg(2.55), deg(-20), false)
	x.is(err, services.ErrInvalid)
	_, err = x.service.Save(ctx, models.TemperatureInput{StoreID: x.stores[0], Slot: "morning", Room: deg(20), Readings: []models.TemperatureInputValue{{UnitID: x.fridge, Value: deg(2)}}}, x.user)
	x.is(err, services.ErrInvalid)
	_, err = x.service.Save(ctx, models.TemperatureInput{StoreID: x.stores[1], Slot: "morning", Room: deg(20), Readings: []models.TemperatureInputValue{{UnitID: x.fridge, Value: deg(2)}}}, x.user)
	x.is(err, services.ErrConflict)

	v, err := x.check("morning", deg(7), deg(-20), false)
	x.ok(err)
	p := v.Units[0].Problem
	if v.Store.Morning.State != "done" || v.Store.Morning.Employee != "Анна К." || *v.Store.Morning.Room != 21.5 || !v.Store.Morning.Fix || p == nil || !p.Restarted || p.Due != "10:50" || v.Units[1].Problem != nil || len(v.Types) == 0 || len(v.Groups) == 0 {
		t.Fatalf("after the morning %+v %+v", v.Store, p)
	}
	_, err = x.check("morning", deg(2), deg(-20), false)
	x.is(err, services.ErrConflict)

	// A correction before the deadline keeps the time of the check.
	x.now = "2026-12-14T10:30"
	in := models.TemperatureInput{StoreID: x.stores[0], Slot: "morning", Fix: true, Employee: "Анна К.", Room: deg(22), Readings: []models.TemperatureInputValue{{UnitID: x.fridge, Value: deg(8)}, {UnitID: x.freezer, Value: deg(-20)}}}
	v, err = x.service.Save(ctx, in, x.user)
	x.ok(err)
	if s := v.Store.Morning; s.At != "2026-12-14T10:20:00" || s.FixedAt != "2026-12-14T10:30:00" || *s.Room != 22 || *v.Units[0].Problem.Value != 8 || len(v.Units[0].Readings) != 1 {
		t.Fatalf("corrected %+v %+v", s, v.Units[0])
	}

	// The control: the restart did not help, so the manager is told; then no more questions.
	x.now = "2026-12-14T11:05"
	if d, m = x.day(""); d.Started != "2026-12-14" || len(d.Problems) != 1 || !d.Problems[0].Problem.Late || m[x.stores[0]].Alarm != 1 || m[x.stores[0]].Off != 0 {
		t.Fatalf("the control is late %+v", d)
	}
	_, err = x.service.Save(ctx, in, x.user)
	x.is(err, services.ErrConflict)
	_, err = x.control(x.fridge, deg(7.5), false)
	x.is(err, services.ErrInvalid)
	v, err = x.control(x.fridge, deg(7.5), true)
	x.ok(err)
	if p = v.Units[0].Problem; !p.Failed || !p.Reported || p.Due != "11:35" || p.Since != "2026-12-14T10:20:00" || v.Units[0].Readings[1].Employee != "Магазин 1" {
		t.Fatalf("the restart failed %+v", p)
	}
	x.now = "2026-12-14T11:35"
	_, err = x.control(x.fridge, nil, false)
	x.ok(err)

	// The next day begins with the unit still off; the evening was missed.
	x.now = "2026-12-15T09:00"
	d, m = x.day("")
	if p = d.Problems[0].Problem; !p.Off || !p.Stale || !p.Reported || p.Since != "2026-12-14T10:20:00" || m[x.stores[0]].Last != "2026-12-14T10:20:00" {
		t.Fatalf("the next morning %+v", p)
	}
	if _, m = x.day("2026-12-14"); m[x.stores[0]].Evening.State != "missed" || m[x.stores[0]].Morning.State != "done" || m[x.stores[0]].Off != 1 {
		t.Fatalf("yesterday %+v", m[x.stores[0]])
	}
	// Before the first check of the network and before the equipment nothing is missed.
	if _, m = x.day("2026-12-12"); m[x.stores[0]].Morning.State != "none" || m[x.stores[0]].NA != "" {
		t.Fatalf("before the journal %+v", m[x.stores[0]])
	}
	if _, m = x.day("2026-12-09"); m[x.stores[0]].NA != "no_units" {
		t.Fatalf("before the equipment %+v", m[x.stores[0]])
	}

	// It works again: a late morning check with the norm closes the problem.
	x.now = "2026-12-15T11:20"
	v, err = x.check("morning", deg(3), deg(-19), false)
	x.ok(err)
	if v.Store.Morning.State != "late" || v.Store.Morning.Minutes != 20 || v.Store.Morning.Fix || v.Units[0].Problem != nil {
		t.Fatalf("a late check %+v", v.Store.Morning)
	}
	if d, _ = x.day(""); len(d.Problems) != 0 {
		t.Fatalf("problems left %+v", d.Problems)
	}
	log, err := x.service.Log(ctx, x.fridge)
	x.ok(err)
	if len(log.Readings) != 4 || log.Readings[2].State != "off" || log.Readings[2].Value != nil || log.Unit.Mode.Hi != 4 {
		t.Fatalf("log %+v", log)
	}
}

// The hours of the day: a day off, a special day, no hours; a store being opened is out of the office list; a unit of a
// model with its own mode is judged by it; deleting a unit deletes its readings.
func TestTemperatureStores(t *testing.T) {
	x := newTemperatureTest(t)
	ctx := context.Background()
	x.now = "2026-12-20T12:00" // a Sunday
	if _, m := x.day(""); m[x.stores[0]].NA != "day_off" {
		t.Fatalf("a day off %+v", m[x.stores[0]])
	}
	_, err := x.check("morning", deg(2), deg(-20), false)
	x.is(err, services.ErrConflict)
	x.exec("INSERT INTO store_special_days(store_id,day,is_open,opens,closes) SELECT id,'2026-12-20',true,'11:30','18:00' FROM stores")
	if _, m := x.day(""); m[x.stores[0]].Morning.Due != "12:30" || m[x.stores[0]].Evening.From != "17:00" {
		t.Fatalf("a special day %+v", m[x.stores[0]])
	}
	x.exec("DELETE FROM store_special_days")
	x.exec("UPDATE stores SET hours=NULL")
	if _, m := x.day(""); m[x.stores[0]].NA != "no_hours" {
		t.Fatalf("no hours %+v", m[x.stores[0]])
	}
	x.exec("UPDATE stores SET status='opening' WHERE code='3'")
	if d, _ := x.day(""); len(d.Stores) != 2 {
		t.Fatalf("a store being opened is listed: %d", len(d.Stores))
	}
	x.exec(`UPDATE equipment_models SET temp_set=5,temp_lo=2,temp_hi=8,alarm_delay=30 WHERE id=(SELECT model_id FROM store_equipment ORDER BY id LIMIT 1)`)
	x.exec(`UPDATE stores SET hours='[["10:00","22:00"],null,null,null,null,null,["10:00","22:00"]]'`)
	v, err := x.check("morning", deg(8), deg(-20), false)
	x.ok(err)
	if v.Units[0].Problem != nil || v.Units[0].Mode.AlarmHi != nil {
		t.Fatalf("the mode of the model %+v", v.Units[0])
	}
	x.ok(x.s.DeleteStoreEquipment(ctx, x.fridge))
	var n int
	x.ok(x.s.db.QueryRow("SELECT count(*) FROM temperature_readings").Scan(&n))
	if n != 1 {
		t.Fatalf("readings left: %d", n)
	}
	for _, day := range []string{"2026-12-21", "2026-12-01", "x"} {
		_, err = x.service.Day(ctx, day)
		x.is(err, services.ErrInvalid)
	}
	_, err = x.service.Store(ctx, uuid.NewString())
	x.is(err, services.ErrNotFound)
	_, err = x.service.Log(ctx, 9999)
	x.is(err, services.ErrNotFound)
}
