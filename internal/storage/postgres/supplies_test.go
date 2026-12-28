package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/services"
	"rms/internal/services/supply"
)

type supplyTest struct {
	*testing.T
	s       *Storage
	service *supply.Service
	day     string
	user    int64
	stores  []string
	paper   int64
	pen     int64
}

func newSupplyTest(t *testing.T) *supplyTest {
	x := &supplyTest{T: t, s: authTestStorage(t), day: "2026-12-14"} // a Monday
	x.service = supply.New(x.s, "UTC").WithClock(func() time.Time {
		v, err := time.Parse(time.DateOnly, x.day)
		if err != nil {
			t.Fatal(err)
		}
		return v.Add(10 * time.Hour)
	})
	ctx := context.Background()
	if err := x.s.db.QueryRowContext(ctx, "INSERT INTO users(name,user_token,password) VALUES('Белова','office','x') RETURNING id").Scan(&x.user); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"01_Тверская", "02_Арбат", "57_Авеню", "ЯЯЯ_Закрыт"} {
		st := models.Store{ID: uuid.New(), Code: string(rune('1' + i)), Name: name, PriceType: uuid.New(), PriceTypePromo: uuid.New()}
		if _, err := x.s.AddStore(ctx, &st); err != nil {
			t.Fatal(err)
		}
		x.stores = append(x.stores, st.ID.String())
	}
	c, err := x.service.SaveCategory(ctx, 0, "Бумага", "paper")
	x.ok(err)
	x.paper, err = x.service.SaveItem(ctx, 0, models.SupplyItemInput{CategoryID: c, Name: "Чековая лента", Unit: "рул", Pack: 10, Max: 60, RestRequired: true, Active: true})
	x.ok(err)
	x.pen, err = x.service.SaveItem(ctx, 0, models.SupplyItemInput{CategoryID: c, Name: "Ручка", Unit: "шт", Pack: 1, Active: true})
	x.ok(err)
	return x
}
func (x *supplyTest) ok(err error) {
	x.Helper()
	if err != nil {
		x.Fatal(err)
	}
}
func (x *supplyTest) is(err, want error) {
	x.Helper()
	if !errors.Is(err, want) {
		x.Fatalf("error %v, want %v", err, want)
	}
}
func (x *supplyTest) count(query string) (n int) {
	x.Helper()
	x.ok(x.s.db.QueryRow(query).Scan(&n))
	return
}

// The weekly schedule: one window a week for 90 days ahead, a request for every open store once, a cancelled and a moved
// day keep their week, a changed day of the order is taken from the next week.
func TestSupplyWeeklySchedule(t *testing.T) {
	x := newSupplyTest(t)
	ctx := context.Background()
	in := models.SupplyGroupInput{Name: "Москва", Weekly: true, OrderDay: 4, DeliveryDay: 2, Stores: []string{x.stores[0], x.stores[1], x.stores[3]}}
	g, err := x.service.SaveGroup(ctx, 0, in)
	x.ok(err)
	v, err := x.service.Schedule(ctx, "2026-12")
	x.ok(err)
	if len(v.Windows) < 15 || v.Windows[0].From != "2026-12-17" || v.Windows[0].To != "2026-12-17" || v.Windows[0].Deliver != "2026-12-22" || v.Windows[1].From != "2026-12-24" {
		t.Fatalf("windows: %+v", v.Windows)
	}
	if n := x.count("SELECT count(*) FROM supply_requests"); n != 0 {
		t.Fatalf("requests before the day: %d", n)
	}
	// The 24th is moved to the 23rd, the 31st is cancelled.
	x.ok(ignore(x.service.SaveWindow(ctx, v.Windows[1].ID, models.SupplyWindowInput{From: "2026-12-23", To: "2026-12-23", Deliver: "2026-12-29"})))
	x.ok(x.service.DeleteWindow(ctx, v.Windows[2].ID))
	x.day = "2026-12-17"
	n, err := x.service.Ensure(ctx)
	x.ok(err)
	if n != 2 {
		t.Fatalf("opened: %d", n)
	}
	n, err = x.service.Ensure(ctx)
	x.ok(err)
	if n != 0 {
		t.Fatalf("opened again: %d", n)
	}
	v, err = x.service.Schedule(ctx, "2026-12")
	x.ok(err)
	if v.Windows[0].Requests != 2 || v.Windows[1].From != "2026-12-23" || v.Windows[1].Nominal != "2026-12-24" || v.Windows[2].From != "2027-01-07" {
		t.Fatalf("after the changes: %+v", v.Windows[:3])
	}
	x.ok(x.service.RestoreDay(ctx, g, "2026-12-31"))
	x.is(x.service.RestoreDay(ctx, g, "2026-12-31"), services.ErrNotFound)
	v, err = x.service.Schedule(ctx, "2026-12")
	x.ok(err)
	if v.Windows[2].From != "2026-12-31" {
		t.Fatalf("restored: %+v", v.Windows[2])
	}
	// This week has had its window: the new day begins with the next one.
	in.OrderDay, in.DeliveryDay = 5, 0
	x.ok(ignore(x.service.SaveGroup(ctx, g, in)))
	v, err = x.service.Schedule(ctx, "2026-12")
	x.ok(err)
	if v.Windows[0].From != "2026-12-17" || v.Windows[1].From != "2026-12-25" || v.Windows[1].Deliver != "" {
		t.Fatalf("a new day: %+v", v.Windows[:2])
	}
	// A store added while the window is open gets its request at once.
	in.OrderDay, in.DeliveryDay, in.Stores = 5, 0, []string{x.stores[0], x.stores[1], x.stores[2]}
	x.ok(ignore(x.service.SaveGroup(ctx, g, in)))
	if n := x.count("SELECT count(*) FROM supply_requests"); n != 3 {
		t.Fatalf("requests: %d", n)
	}
	// Not filled when the next window opens: gone, only in «Все».
	x.day = "2026-12-25"
	x.ok(ignore(x.service.Ensure(ctx)))
	list, err := x.service.Requests(ctx, "2026-12")
	x.ok(err)
	gone := 0
	for _, r := range list.Requests {
		if r.Gone {
			gone++
		}
	}
	if len(list.Requests) != 6 || gone != 3 || list.First != "2026-12" {
		t.Fatalf("list: %d gone %d first %s", len(list.Requests), gone, list.First)
	}
	x.is(x.service.DeleteGroup(ctx, g), services.ErrConflict)
}
func ignore[T any](_ T, err error) error { return err }

// The monthly schedule: one window a month, no crossing, the months already set are left out of the repeats.
func TestSupplyMonthlySchedule(t *testing.T) {
	x := newSupplyTest(t)
	ctx := context.Background()
	g, err := x.service.SaveGroup(ctx, 0, models.SupplyGroupInput{Name: "Юг", OrderDay: 1, Stores: x.stores[:1]})
	x.ok(err)
	x.ok(ignore(x.service.SaveWindow(ctx, 0, models.SupplyWindowInput{GroupID: g, From: "2027-02-10", To: "2027-02-12"})))
	left, err := x.service.SaveWindow(ctx, 0, models.SupplyWindowInput{GroupID: g, From: "2026-12-14", To: "2026-12-16", Deliver: "2026-12-24", Repeat: 2})
	x.ok(err)
	if left != 1 {
		t.Fatalf("left: %d", left)
	}
	_, err = x.service.SaveWindow(ctx, 0, models.SupplyWindowInput{GroupID: g, From: "2026-12-28", To: "2026-12-29"})
	x.is(err, services.ErrConflict)
	_, err = x.service.SaveWindow(ctx, 0, models.SupplyWindowInput{GroupID: g, From: "2027-03-28", To: "2027-03-29", Deliver: "2027-03-29"})
	x.is(err, services.ErrInvalid)
	v, err := x.service.Schedule(ctx, "2026-12")
	x.ok(err)
	if len(v.Windows) != 3 || v.Windows[0].Requests != 1 || v.Windows[1].From != "2027-01-14" || v.Windows[1].Deliver != "2027-01-24" {
		t.Fatalf("windows: %+v", v.Windows)
	}
	// The first day of an open window stays, the others move.
	_, err = x.service.SaveWindow(ctx, v.Windows[0].ID, models.SupplyWindowInput{From: "2026-12-13", To: "2026-12-16"})
	x.is(err, services.ErrConflict)
	x.ok(ignore(x.service.SaveWindow(ctx, v.Windows[0].ID, models.SupplyWindowInput{From: "2026-12-14", To: "2026-12-18"})))
	x.is(x.service.DeleteGroup(ctx, g), services.ErrConflict)
	// The unfilled request goes with its window.
	x.ok(x.service.DeleteWindow(ctx, v.Windows[0].ID))
	if n := x.count("SELECT count(*) FROM supply_requests"); n != 0 {
		t.Fatalf("requests: %d", n)
	}
}

func n(v int) *int { return &v }

// The way of a request: the form of the store, the corrections of the office, the picking, the receipt.
func TestSupplyRequestWay(t *testing.T) {
	x := newSupplyTest(t)
	ctx := context.Background()
	g, err := x.service.SaveGroup(ctx, 0, models.SupplyGroupInput{Name: "Юг", OrderDay: 1, Stores: x.stores[:2]})
	x.ok(err)
	x.ok(ignore(x.service.SaveWindow(ctx, 0, models.SupplyWindowInput{GroupID: g, From: "2026-12-14", To: "2026-12-16", Deliver: "2026-12-24"})))
	store := x.stores[0]
	view, err := x.service.Store(ctx, store)
	x.ok(err)
	if len(view.Requests) != 1 || len(view.Items) != 2 || view.Requests[0].ID != 1001 {
		t.Fatalf("store: %+v", view)
	}
	id := view.Requests[0].ID
	draft := models.SupplyDraft{StoreID: store, Lines: []models.SupplyDraftLine{{ItemID: x.paper, Ordered: 11}, {ItemID: x.pen, Ordered: 3}}, Comment: " Срочно "}
	r, err := x.service.Draft(ctx, id, draft, false, x.user)
	x.ok(err)
	if r.Status != 0 || r.Line(x.paper).Ordered != 20 || r.Comment != "Срочно" {
		t.Fatalf("draft: %+v", r)
	}
	// The rest of the tape must be told; another store does not touch the request.
	_, err = x.service.Draft(ctx, id, draft, true, x.user)
	x.is(err, services.ErrInvalid)
	other := draft
	other.StoreID = x.stores[1]
	_, err = x.service.Draft(ctx, id, other, false, x.user)
	x.is(err, services.ErrNotFound)
	draft.Lines[0].Rest = n(0)
	r, err = x.service.Draft(ctx, id, draft, true, x.user)
	x.ok(err)
	if r.Status != 1 || r.Line(x.paper).ToShip != 20 || r.History[len(r.History)-1].Author != "01_Тверская" {
		t.Fatalf("sent: %+v", r)
	}
	x.is(x.service.DeleteItem(ctx, x.pen), services.ErrConflict)
	// The office ships less, takes it into the picking, returns it: its corrections go.
	r, err = x.service.SetLine(ctx, id, models.SupplyLineInput{ItemID: x.paper, Value: 15})
	x.ok(err)
	if r.Fixed != 1 || r.Line(x.paper).ToShip != 15 {
		t.Fatalf("corrected: %+v", r)
	}
	x.ok(x.service.Next(ctx, []int64{id}, 1, x.user))
	x.is(x.service.Next(ctx, []int64{id}, 1, x.user), services.ErrConflict)
	r, err = x.service.Return(ctx, id, "Лент слишком много", "2026-12-20", x.user)
	x.ok(err)
	if r.Status != 0 || r.Extended != "2026-12-20" || r.Reason == "" || r.Line(x.paper).ToShip != 0 || r.Line(x.paper).Shipped != nil || r.Line(x.paper).Ordered != 20 {
		t.Fatalf("returned: %+v", r)
	}
	x.day = "2026-12-20"
	r, err = x.service.Draft(ctx, id, draft, true, x.user)
	x.ok(err)
	if r.Reason != "" {
		t.Fatalf("the reason stays: %+v", r)
	}
	// The picker: the first mark takes it into the picking, not all is there; not shipped until all is marked.
	r, err = x.service.Mark(ctx, id, x.paper, models.SupplyMark{Picked: true, Quantity: 18}, x.user)
	x.ok(err)
	if r.Status != 2 || *r.Line(x.paper).Shipped != 18 || *r.Line(x.paper).Needed != 20 || r.PickDone != 1 || r.PickTotal != 2 {
		t.Fatalf("marked: %+v", r)
	}
	_, err = x.service.Mark(ctx, id, x.paper, models.SupplyMark{Picked: true, Quantity: 21}, x.user)
	x.is(err, services.ErrInvalid)
	_, err = x.service.Ship(ctx, id, models.SupplyPicker{}, x.user)
	x.is(err, services.ErrConflict)
	_, err = x.service.Edit(ctx, id, store, x.user)
	x.is(err, services.ErrConflict)
	r, err = x.service.Mark(ctx, id, x.paper, models.SupplyMark{}, x.user)
	x.ok(err)
	if *r.Line(x.paper).Shipped != 20 || r.Line(x.paper).Picked || r.Status != 2 {
		t.Fatalf("mark off: %+v", r)
	}
	x.ok(ignore(x.service.Mark(ctx, id, x.paper, models.SupplyMark{Picked: true, Quantity: 18}, x.user)))
	x.ok(ignore(x.service.Mark(ctx, id, x.pen, models.SupplyMark{Picked: true, Quantity: 3}, x.user)))
	r, err = x.service.Ship(ctx, id, models.SupplyPicker{}, x.user)
	x.ok(err)
	if r.Status != 3 || r.PickedBy != "Белова" || r.PickedAt == "" || r.History[len(r.History)-1].Text != "Собрана и отгружена, не хватает: 1 позиция" {
		t.Fatalf("shipped: %+v", r)
	}
	q, err := x.service.Queue(ctx)
	x.ok(err)
	if len(q.Requests) != 1 {
		t.Fatalf("queue: %+v", q.Requests)
	}
	var picker int64
	x.ok(x.s.db.QueryRow(`INSERT INTO users(name,user_token,password,badge,position) VALUES('Орлов Пётр','picker','x','4600',(SELECT id FROM positions WHERE name='supplies-picker')) RETURNING id`).Scan(&picker))
	found, err := x.service.PickerByBadge(ctx, " 4600 ")
	x.ok(err)
	if found.ID != picker {
		t.Fatalf("by the badge: %+v", found)
	}
	_, err = x.service.PickerByBadge(ctx, "4601")
	x.is(err, services.ErrNotFound)
	r, err = x.service.Undo(ctx, id, models.SupplyPicker{Picker: picker}, x.user)
	x.ok(err)
	if r.Status != 2 || r.PickDone != 2 || r.PickedBy != "" {
		t.Fatalf("undone: %+v", r)
	}
	if h := r.History[len(r.History)-1]; h.Author != "Орлов Пётр" {
		t.Fatalf("undone by: %+v", h)
	}
	_, err = x.service.Ship(ctx, id, models.SupplyPicker{Picker: x.user}, x.user)
	x.is(err, services.ErrNotFound)
	r, err = x.service.Ship(ctx, id, models.SupplyPicker{Picker: picker}, x.user)
	x.ok(err)
	if r.PickedBy != "Орлов Пётр" || r.History[len(r.History)-1].Author != "Орлов Пётр" {
		t.Fatalf("shipped by a badge: %+v", r)
	}
	done, err := x.s.ExecutorPickers(ctx, "2026-12-01", "2026-12-31")
	x.ok(err)
	if len(done) != 1 || done[0].ID != picker || done[0].Requests != 1 || done[0].Badge != "4600" {
		t.Fatalf("the results: %+v", done)
	}
	x.ok(ignore(x.s.db.Exec("UPDATE users SET name='Белов' WHERE id=$1", picker)))
	if done, err = x.s.ExecutorPickers(ctx, "2026-12-01", "2026-12-31"); err != nil || len(done) != 2 || done[0].ID != 0 || done[0].Name != "Орлов Пётр" || done[1].Requests != 0 {
		t.Fatalf("a name no picker has: %+v %v", done, err)
	}
	x.day = "2026-12-21"
	_, err = x.service.Undo(ctx, id, models.SupplyPicker{}, x.user)
	x.is(err, services.ErrConflict)
	// The store: two pens are missing.
	_, err = x.service.Accept(ctx, id, models.SupplyAccept{StoreID: store, Lack: map[int64]int{x.pen: 4}}, x.user)
	x.is(err, services.ErrInvalid)
	r, err = x.service.Accept(ctx, id, models.SupplyAccept{StoreID: store, Lack: map[int64]int{x.pen: 2}, Comment: "Коробка вскрыта"}, x.user)
	x.ok(err)
	if r.Status != 4 || *r.Line(x.pen).Received != 1 || *r.Line(x.paper).Received != 18 || r.Short != 1 || r.Fixed != 1 || r.History[len(r.History)-1].Text != "Получена, недостача: 1 позиция. Коробка вскрыта" {
		t.Fatalf("received: %+v", r)
	}
	_, err = x.service.Back(ctx, id, x.user)
	x.is(err, services.ErrConflict)
	view, err = x.service.Store(ctx, store)
	x.ok(err)
	if len(view.Requests) != 1 || view.Requests[0].Status != 4 {
		t.Fatalf("the received one on the tile: %+v", view.Requests)
	}
	// An extra request: the last time is remembered, the office fills it itself.
	_, err = x.service.Create(ctx, models.SupplyRequestInput{Kind: "new", StoreID: store, To: "2026-12-22"}, x.user)
	x.is(err, services.ErrConflict)
	r, err = x.service.Create(ctx, models.SupplyRequestInput{Kind: "add", StoreID: store, To: "2026-12-22"}, x.user)
	x.ok(err)
	view, err = x.service.Store(ctx, store)
	x.ok(err)
	if len(view.Requests) != 1 || view.Requests[0].Previous == nil || view.Requests[0].Previous.Items[x.paper] != 20 {
		t.Fatalf("previous: %+v", view.Requests)
	}
	_, err = x.service.Submit(ctx, r.ID, x.user)
	x.is(err, services.ErrInvalid)
	r, err = x.service.SetLine(ctx, r.ID, models.SupplyLineInput{ItemID: x.paper, Add: true})
	x.ok(err)
	if r.Line(x.paper).Ordered != 10 || r.Line(x.paper).ToShip != 0 {
		t.Fatalf("added: %+v", r.Lines)
	}
	r, err = x.service.Submit(ctx, r.ID, x.user)
	x.ok(err)
	if r.Status != 1 || r.Line(x.paper).ToShip != 10 {
		t.Fatalf("filled by the office: %+v", r)
	}
	x.is(x.service.Delete(ctx, r.ID), services.ErrConflict)
	// A new store: the typical set in the packs, without the limit and the rests.
	x.ok(x.service.PatchItem(ctx, x.paper, models.SupplyItemPatch{Kit: n(75)}))
	r, err = x.service.Create(ctx, models.SupplyRequestInput{Kind: "new", StoreID: x.stores[2], To: "2026-12-22", Deliver: "2026-12-28"}, x.user)
	x.ok(err)
	if len(r.Lines) != 1 || r.Lines[0].Ordered != 80 {
		t.Fatalf("the typical set: %+v", r.Lines)
	}
	x.ok(x.service.Delete(ctx, r.ID))
	list, err := x.service.Print(ctx, []int64{id, r.ID})
	x.ok(err)
	if len(list) != 1 || len(list[0].Lines) != 2 {
		t.Fatalf("print: %+v", list)
	}
}

// The photo of a position is kept with it and removed by an empty one; a repeated name is a conflict; a used category
// stays.
func TestSupplyItems(t *testing.T) {
	x := newSupplyTest(t)
	ctx := context.Background()
	c, err := x.s.SupplyCatalog(ctx)
	x.ok(err)
	category := c.Categories[0].ID
	_, err = x.service.SaveItem(ctx, 0, models.SupplyItemInput{CategoryID: category, Name: "ручка", Unit: "шт", Pack: 1})
	x.is(err, services.ErrConflict)
	x.is(x.service.DeleteCategory(ctx, category), services.ErrConflict)
	png := []byte("\x89PNG\r\n\x1a\n0000")
	in := models.SupplyItemInput{CategoryID: category, Name: "Ручка", Unit: "шт", Pack: 1, Photo: &png}
	x.ok(ignore(x.service.SaveItem(ctx, x.pen, in)))
	if v, err := x.service.Photo(ctx, x.pen); err != nil || v.Type != "image/png" || string(v.Content) != string(png) {
		t.Fatalf("photo: %+v %v", v, err)
	}
	in.Photo = nil
	x.ok(ignore(x.service.SaveItem(ctx, x.pen, in)))
	x.ok(ignore(x.service.Photo(ctx, x.pen)))
	in.Photo = &[]byte{}
	x.ok(ignore(x.service.SaveItem(ctx, x.pen, in)))
	x.is(ignore(x.service.Photo(ctx, x.pen)), services.ErrNotFound)
	bad := []byte("<html>")
	in.Photo = &bad
	x.is(ignore(x.service.SaveItem(ctx, x.pen, in)), services.ErrInvalid)
	second, err := x.service.SaveCategory(ctx, 0, "Моющие", "spray")
	x.ok(err)
	x.ok(x.service.MoveCategory(ctx, second, -1))
	x.is(x.service.MoveCategory(ctx, second, -1), services.ErrConflict)
	if c, err = x.s.SupplyCatalog(ctx); err != nil || c.Categories[0].ID != second {
		t.Fatalf("moved: %+v %v", c.Categories, err)
	}
	x.ok(x.service.DeleteCategory(ctx, second))
	x.ok(x.service.DeleteItem(ctx, x.pen))
}
