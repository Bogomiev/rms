package postgres

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"rms/internal/domain/models"
	"rms/internal/services"
	"rms/internal/services/equipmentrequest"
	"rms/internal/services/executor"
	"rms/internal/services/user"
)

type equipmentTest struct {
	*temperatureTest
	requests   *equipmentrequest.Service
	executors  *executor.Service
	technician int64
	region     int64
}

// The stores of newTemperatureTest are in a region with the technician «Сергей Н.».
func newEquipmentTest(t *testing.T) *equipmentTest {
	x := &equipmentTest{temperatureTest: newTemperatureTest(t)}
	clock := func() time.Time {
		v, _ := time.Parse("2006-01-02T15:04", x.now)
		return v
	}
	x.requests = equipmentrequest.New(x.s, "UTC").WithClock(clock)
	x.executors = executor.New(x.s, user.New(slog.New(slog.DiscardHandler), x.s), "UTC").WithClock(clock)
	x.ok(x.s.db.QueryRow("SELECT id FROM regions WHERE name='Москва'").Scan(&x.region))
	x.exec("UPDATE stores SET region_id=(SELECT id FROM regions WHERE name='Москва')")
	x.ok(x.s.db.QueryRow(`INSERT INTO users(name,user_token,password,position) VALUES('Сергей Н.','master','x',(SELECT id FROM positions WHERE name='technician')) RETURNING id`).Scan(&x.technician))
	return x
}

// open is the only open request of the first store.
func (x *equipmentTest) open() models.EquipmentRequest {
	x.Helper()
	v, err := x.requests.Store(context.Background(), x.stores[0])
	x.ok(err)
	for _, q := range v.Requests {
		if q.Status != models.EquipmentDone {
			return q
		}
	}
	x.Fatalf("no open requests: %+v", v.Requests)
	return models.EquipmentRequest{}
}
func (x *equipmentTest) last(q models.EquipmentRequest, status, text string) {
	x.Helper()
	if q.Status != status || len(q.Events) == 0 || !strings.Contains(q.Events[len(q.Events)-1].Text, text) {
		x.Fatalf("want %s %q: %+v", status, text, q)
	}
}
func (x *equipmentTest) act(id int64, in models.EquipmentAction) models.EquipmentRequest {
	x.Helper()
	c, err := x.requests.Act(context.Background(), id, in, x.technician)
	x.ok(err)
	return *c.Request
}

// A unit that does not work opens a request by itself; the technician repairs it, the store finds it out of order again, he
// returns to it and the norm closes the request.
func TestEquipmentRequestOfReading(t *testing.T) {
	x := newEquipmentTest(t)
	ctx := context.Background()
	_, err := x.check("morning", nil, deg(-20), false)
	x.ok(err)
	q := x.open()
	x.last(q, models.EquipmentNew, "Магазин отметил: не работает.")
	if q.Number != "1412-1" || !q.Off || q.Unit.ID != x.fridge || q.Unit.State != "off" || q.Events[0].Author != "Анна К." || q.Store.Region != "Москва" {
		t.Fatalf("opened %+v", q)
	}
	// A correction before the deadline: it was a mistake, the request is closed; the next one gets the next number.
	x.now = "2026-12-14T10:25"
	fix := func(v *float64) {
		_, err := x.service.Save(ctx, models.TemperatureInput{StoreID: x.stores[0], Slot: "morning", Fix: true, Employee: "Анна К.", Room: deg(22),
			Readings: []models.TemperatureInputValue{{UnitID: x.fridge, Value: v, Off: v == nil}, {UnitID: x.freezer, Value: deg(-20)}}}, x.user)
		x.ok(err)
	}
	fix(deg(3))
	v, err := x.requests.Store(ctx, x.stores[0])
	x.ok(err)
	if len(v.Requests) != 1 || v.Requests[0].ClosedAt != "2026-12-14T10:25:00" || len(v.Types) == 0 {
		t.Fatalf("closed by the correction %+v", v)
	}
	fix(nil)
	fix(nil)
	if q = x.open(); q.Number != "1412-2" || len(q.Events) != 1 {
		t.Fatalf("the next request %+v", q)
	}

	// The technician: only his own steps, the free requests of his regions.
	mine, err := x.requests.Mine(ctx, x.technician)
	x.ok(err)
	if len(mine.Requests) != 1 || mine.Requests[0].Store.Closes != "22:00" || mine.Me.Name != "Сергей Н." {
		t.Fatalf("free %+v", mine)
	}
	var other int64
	x.ok(x.s.db.QueryRow("SELECT id FROM regions WHERE name='Сочи'").Scan(&other))
	x.ok(x.s.SaveTechnician(ctx, x.technician, models.TechnicianInput{Phone: "+7 900", RegionIDs: []int64{other}}))
	if mine, err = x.requests.Mine(ctx, x.technician); err != nil || len(mine.Requests) != 0 || mine.Me.Phone != "+7 900" || mine.Me.Regions[0] != "Сочи" {
		t.Fatalf("another region %+v %v", mine, err)
	}
	repair := models.EquipmentAction{Action: "repaired", Works: []string{"Заправка фреоном", "Другое"}, Comment: "сменил фильтр", Value: deg(4.5)}
	_, err = x.requests.Act(ctx, q.ID, repair, x.technician)
	x.is(err, services.ErrConflict)
	_, err = x.requests.Act(ctx, q.ID, models.EquipmentAction{Action: "take", Visit: "2026-12-14T10:00"}, x.technician)
	x.is(err, services.ErrInvalid)
	q = x.act(q.ID, models.EquipmentAction{Action: "take", Visit: "2026-12-14T12:00"})
	x.last(q, models.EquipmentWork, "Взято в работу: Сергей Н., сегодня до 12:00")
	if q.TechnicianPhone != "+7 900" {
		t.Fatalf("taken %+v", q)
	}
	_, err = x.requests.Act(ctx, q.ID, repair, x.user)
	x.is(err, services.ErrConflict)
	x.now = "2026-12-14T12:01"
	if q = x.open(); !q.Late {
		t.Fatal("the visit is late")
	}
	x.last(x.act(q.ID, models.EquipmentAction{Action: "visit", Visit: "2026-12-15T14:00"}), models.EquipmentWork, "Выезд перенесён: завтра до 14:00")
	for _, bad := range []models.EquipmentAction{{Action: "repaired", Works: []string{"Другое"}, Value: deg(4)}, {Action: "repaired", Works: []string{"Разморозка"}}, {Action: "part", Part: "термостат"}, {Action: "x"}} {
		_, err = x.requests.Act(ctx, q.ID, bad, x.technician)
		x.is(err, services.ErrInvalid)
	}
	x.last(x.act(q.ID, repair), models.EquipmentCheck, "Заправка фреоном, сменил фильтр. После ремонта +4,5 °C")

	// The store controls the unit in half an hour.
	sheet, err := x.service.Store(ctx, x.stores[0])
	x.ok(err)
	if u := sheet.Units[0]; u.Request == nil || u.Problem == nil || !u.Problem.Repaired || u.Problem.Due != "12:31" || u.Problem.Late {
		t.Fatalf("after the repair %+v %+v", u.Request, u.Problem)
	}
	x.now = "2026-12-14T12:35"
	_, err = x.control(x.fridge, deg(9), false)
	x.ok(err)
	q = x.open()
	x.last(q, models.EquipmentBack, "Замер магазина после ремонта: +9 °C")
	if q.Off || q.Late {
		t.Fatalf("out of order again %+v", q)
	}
	x.last(x.act(q.ID, repair), models.EquipmentCheck, "После ремонта")
	x.now = "2026-12-14T13:10"
	_, err = x.control(x.fridge, deg(3), false)
	x.ok(err)
	card, err := x.requests.Card(ctx, q.ID)
	x.ok(err)
	x.last(*card.Request, models.EquipmentDone, "Замер магазина в норме: +3 °C. Заявка закрыта.")
	if len(card.Readings) != 3 {
		t.Fatalf("readings %+v", card.Readings)
	}
	if card, err = x.requests.Scan(ctx, x.fridge); err != nil || card.Request != nil || card.Unit.Mode == nil || card.Store.Name != "01_Тверская" {
		t.Fatalf("scanned %+v %v", card, err)
	}

	// «Исполнители»: the technician closed one request in 2.75 hours, the seller handed in the checks.
	e, err := x.executors.List(ctx, "", "")
	x.ok(err)
	if m := e.Technicians[0]; e.From != "2026-12-01" || len(e.Technicians) != 1 || m.Closed != 1 || m.Work != 0 || m.Hours == nil || *m.Hours != 2.8 {
		t.Fatalf("executors %+v", e)
	}
	if len(e.Sellers) != 1 || e.Sellers[0].Name != "Анна К." || e.Sellers[0].Checks != 1 || e.Sellers[0].Shifts != 0 {
		t.Fatalf("sellers %+v", e.Sellers)
	}
	_, err = x.executors.List(ctx, "2026-12-14", "2026-12-01")
	x.is(err, services.ErrInvalid)
}

// The restart that did not help and the word of the store open a request too; the office gives it to a contractor and to a
// technician.
func TestEquipmentRequestOffice(t *testing.T) {
	x := newEquipmentTest(t)
	ctx := context.Background()
	_, err := x.check("morning", deg(7), deg(-17), false)
	x.ok(err)
	x.now = "2026-12-14T10:50"
	_, err = x.control(x.fridge, deg(7.5), true)
	x.ok(err)
	x.last(x.open(), models.EquipmentNew, "Температура не в норме: +7,5 °C. Перезапуск не помог.")
	_, err = x.service.Save(ctx, models.TemperatureInput{StoreID: x.stores[0], Slot: "control", Employee: "Анна К.", Readings: []models.TemperatureInputValue{{UnitID: x.freezer, Value: deg(-16), Request: true, Comment: " гудит "}}}, x.user)
	x.ok(err)

	contractor := func(id int64, name string, active bool, stores ...string) int64 {
		id, err := x.requests.SaveContractor(ctx, id, models.EquipmentContractorInput{Name: name, Days: 4, Phone: "1", Active: active, StoreIDs: stores})
		x.ok(err)
		return id
	}
	a, b := contractor(0, "Холод", true, x.stores[0], x.stores[1]), contractor(0, "Сервис", false, x.stores[1])
	_, err = x.requests.SaveContractor(ctx, 0, models.EquipmentContractorInput{Name: "холод ", Days: 4})
	x.is(err, services.ErrConflict)
	_, err = x.requests.SaveContractor(ctx, 99, models.EquipmentContractorInput{Name: "Нет", Days: 4})
	x.is(err, services.ErrNotFound)

	o, err := x.requests.Office(ctx)
	x.ok(err)
	if len(o.Requests) != 2 || len(o.Contractors) != 2 || len(o.Contractors[0].StoreIDs) != 1 || o.Contractors[0].ID != a || len(o.Technicians) != 1 || len(o.Stores) != 3 {
		t.Fatalf("office %+v", o)
	}
	q, err := x.requests.Request(ctx, o.Requests[1].ID)
	x.ok(err)
	x.last(q, models.EquipmentNew, "Заявку создал магазин: −16 °C. Контрольный замер в 11:20. Комментарий: гудит")

	for _, bad := range []models.EquipmentAssign{{}, {TechnicianID: x.technician, ContractorID: a}, {ContractorID: a}, {ContractorID: a, Due: "2026-12-13"}, {ContractorID: b, Due: "2026-12-20"}, {TechnicianID: x.user}} {
		_, err = x.requests.Assign(ctx, q.ID, bad, x.user)
		x.is(err, services.ErrInvalid)
	}
	q, err = x.requests.Assign(ctx, q.ID, models.EquipmentAssign{ContractorID: a, Due: "2026-12-15", Comment: "№ 7"}, x.user)
	x.ok(err)
	x.last(q, models.EquipmentExt, "Центральный офис передал подрядчику: Холод, срок до 15.12. № 7")
	x.now = "2026-12-16T10:00"
	if q, err = x.requests.Request(ctx, q.ID); err != nil || !q.Late {
		t.Fatalf("the term has passed %+v %v", q, err)
	}
	x.last(x.act(q.ID, models.EquipmentAction{Action: "contractor", ContractorID: a, Due: "2026-12-18"}), models.EquipmentExt, "Новый срок у подрядчика до 18.12")
	x.last(x.act(q.ID, models.EquipmentAction{Action: "part", Part: "вентилятор", Due: "2026-12-20"}), models.EquipmentPart, "Ответ подрядчика Холод: Нужна запчасть: вентилятор, до 20.12")
	q = x.act(q.ID, models.EquipmentAction{Action: "visit", Visit: "2026-12-16T18:00"})
	x.last(q, models.EquipmentWork, "Запчасть есть, время выезда: сегодня до 18:00")
	x.last(x.act(q.ID, models.EquipmentAction{Action: "replace", Comment: "компрессор сгорел"}), models.EquipmentReplace, "Нужна замена: компрессор сгорел")
	q, err = x.requests.Assign(ctx, q.ID, models.EquipmentAssign{TechnicianID: x.technician}, x.user)
	x.ok(err)
	x.last(q, models.EquipmentWork, "Центральный офис назначил мастера: Сергей Н.")

	// Two at once: the second one works with an old version.
	stale := q
	x.act(q.ID, models.EquipmentAction{Action: "visit", Visit: "2026-12-16T19:00"})
	x.is(services.PersonnelError(x.s.SaveEquipmentRequest(ctx, stale)), services.ErrConflict)
	// A unit has one open request.
	x.is(services.PersonnelError(x.s.SaveEquipmentRequest(ctx, models.EquipmentRequest{Store: q.Store, Unit: q.Unit, Status: "new", OpenedAt: "2026-12-16T10:00:00"})), services.ErrConflict)
}
