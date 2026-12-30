package postgres

import (
	"context"
	"fmt"
	"testing"

	"rms/internal/domain/models"
	"rms/internal/services"
	"rms/internal/services/territory"
	"rms/internal/storage"
)

func (x *equipmentTest) person(id int64) models.Executor {
	x.Helper()
	list, err := x.s.ExecutorPeople(context.Background(), id, "UTC")
	x.ok(err)
	if len(list) != 1 {
		x.Fatalf("executor %d: %+v", id, list)
	}
	return list[0]
}

// A technician made in «Исполнители» is a user with a position of its own; a picker comes in by the badge.
func TestExecutorsMade(t *testing.T) {
	x := newEquipmentTest(t)
	ctx := context.Background()
	made, err := x.executors.Add(ctx, models.ExecutorInput{Type: "technician", Name: " Олег  П. ", Phone: "+7 900", RegionIDs: []int64{x.region}})
	x.ok(err)
	if made.UserCredentials == nil || len(made.PIN) != 5 || len(made.UserToken) != 32 {
		t.Fatalf("the credentials %+v", made)
	}
	v := x.person(made.ID)
	if v.Name != "Олег П." || v.Phone != "+7 900" || len(v.RegionIDs) != 1 || v.UserID == nil || v.Badge != "" {
		t.Fatalf("the technician %+v", v)
	}
	x.ok(x.executors.Save(ctx, made.ID, models.ExecutorInput{Type: "technician", Name: "Олег Петров", Phone: "1", Blocked: true}))
	list, err := x.s.Technicians(ctx, *v.UserID)
	x.ok(err)
	if len(list) != 1 || list[0].Name != "Олег Петров" || list[0].Phone != "1" || len(list[0].RegionIDs) != 0 {
		t.Fatalf("saved %+v", list)
	}
	if u, err := x.s.UserByID(ctx, *v.UserID); err != nil || u.LoginBlockedUntil == nil || u.LoginBlockedUntil.Year() < 2900 {
		t.Fatalf("a blocked technician signs in %+v %v", u, err)
	}
	x.is(x.executors.Save(ctx, made.ID, models.ExecutorInput{Type: "picker", Name: "Олег Петров"}), services.ErrInvalid)
	// An unknown region leaves no user behind.
	_, err = x.executors.Add(ctx, models.ExecutorInput{Type: "technician", Name: "Лишний", RegionIDs: []int64{999999}})
	x.is(err, services.ErrConflict)
	var n int
	x.ok(x.s.db.QueryRow("SELECT count(*) FROM users WHERE name='Лишний'").Scan(&n))
	if n != 0 {
		t.Fatal("a user without the regions stays")
	}
	x.ok(x.executors.Delete(ctx, made.ID))
	x.ok(x.s.db.QueryRow("SELECT count(*) FROM users WHERE id=$1", *v.UserID).Scan(&n))
	if n != 0 {
		t.Fatal("the user of a deleted technician stays")
	}

	picker, err := x.executors.Add(ctx, models.ExecutorInput{Type: "picker", Name: "Орлов Пётр"})
	x.ok(err)
	if v = x.person(picker.ID); len(v.Badge) != 10 || v.Badge[:2] != "77" || v.PrintedAt != "" || v.BadgeAt == "" {
		t.Fatalf("the badge %+v", v)
	}
	_, err = x.executors.Add(ctx, models.ExecutorInput{Type: "warehouse", Name: "орлов  петр"})
	x.is(err, services.ErrConflict)
	// The sellers come from 1C only.
	seller := models.ExecutorInput{Type: "seller", Name: "Орлов Пётр", StoreID: x.stores[0]}
	_, err = x.executors.Add(ctx, seller)
	x.is(err, services.ErrInvalid)
	x.is(x.executors.Save(ctx, picker.ID, seller), services.ErrInvalid)
	x.ok(x.executors.Printed(ctx, []int64{picker.ID}))
	if x.person(picker.ID).PrintedAt == "" {
		t.Fatal("printed")
	}
	x.ok(x.executors.Reissue(ctx, picker.ID, ""))
	old, next := v.Badge, x.person(picker.ID)
	if next.Badge == old || next.PrintedAt != "" {
		t.Fatalf("reissued %+v", next)
	}
	_, err = x.s.PickerByBadge(ctx, old)
	x.is(err, storage.ErrNotFound)
	// The badge the person has already; the case does not matter.
	x.ok(x.executors.Reissue(ctx, picker.ID, " ab-100 "))
	found, err := x.s.PickerByBadge(ctx, "AB-100")
	x.ok(err)
	if found.ID != picker.ID || found.Name != "Орлов Пётр" {
		t.Fatalf("by the badge %+v", found)
	}
	e, err := x.executors.List(ctx, "", "")
	x.ok(err)
	if len(e.Pickers) != 1 || e.Pickers[0].ID != picker.ID || e.Pickers[0].Badge != "ab-100" || e.Pickers[0].Requests != 0 {
		t.Fatalf("the pickers %+v", e.Pickers)
	}
	x.ok(x.executors.Save(ctx, picker.ID, models.ExecutorInput{Type: "picker", Name: "Орлов Пётр", Blocked: true}))
	_, err = x.s.PickerByBadge(ctx, "ab-100")
	x.is(err, storage.ErrNotFound)
	_, err = x.s.PickerName(ctx, picker.ID)
	x.is(err, storage.ErrNotFound)
}

// The sellers: of 1C — taken in with the first scan, made here — known by the badge of RMS till 1C knows them.
func TestExecutorSellers(t *testing.T) {
	x := newEquipmentTest(t)
	ctx := context.Background()
	shop := territory.New(x.s, "UTC")
	in := func(id, name string) error {
		return shop.SellerEvent(ctx, models.SellerEvent{StoreID: x.stores[0], SellerID: id, SellerName: name, Kind: "in"}, x.user)
	}
	check := func(badge string, seller *models.OneCSeller) models.SellerChecked {
		t.Helper()
		v, err := x.executors.CheckSeller(ctx, models.SellerCheck{Badge: badge, Seller: seller})
		x.ok(err)
		return v
	}
	if v := check("111", nil); v.Seller != nil || v.Refused != "" {
		t.Fatalf("an unknown badge %+v", v)
	}
	// An administrator comes in without a badge: the store sees the administrator, «Исполнители» does not; the user of 1C is of the
	// card linked to the administrator.
	admin, err := x.executors.AdminSeller(ctx, x.user)
	x.ok(err)
	if admin.Seller == nil || admin.Seller.ID != fmt.Sprintf("admin-%d", x.user) || admin.Seller.Name == "" || admin.Seller.UserID != "" {
		t.Fatalf("the administrator %+v", admin.Seller)
	}
	x.ok(in(admin.Seller.ID, admin.Seller.Name))
	var events, cards int
	x.ok(x.s.db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM seller_events WHERE seller_id LIKE 'admin-%'),(SELECT count(*) FROM executors WHERE type='seller')").Scan(&events, &cards))
	if events != 1 || cards != 0 {
		t.Fatalf("the administrator in the store: %d events, %d cards", events, cards)
	}
	_, err = x.executors.AdminSeller(ctx, 999999)
	x.is(err, services.ErrNotFound)
	check("111", &models.OneCSeller{ID: "c-1", Name: "Анна Смирнова", UserID: "u-1"})
	x.ok(in("c-1", "Анна Смирнова"))
	people, err := x.executors.People(ctx)
	x.ok(err)
	var anna models.Executor
	for _, v := range people.Executors {
		if v.Name == "Анна Смирнова" {
			anna = v
		}
	}
	if !anna.OneC || anna.OneCBadge != "111" || anna.StoreID != x.stores[0] || len(anna.Places) != 1 || !anna.Places[0].Now {
		t.Fatalf("the seller of 1C %+v", anna)
	}
	// The badge of 1C is asked from 1C till RMS makes its own; then it is refused and the new one gives the user of 1C.
	if v := check("111", nil); v.Seller != nil || v.Refused != "" {
		t.Fatalf("the badge of 1C %+v", v)
	}
	_, err = x.s.db.ExecContext(ctx, "UPDATE executors SET user_id=$1 WHERE id=$2", x.user, anna.ID)
	x.ok(err)
	if admin, err = x.executors.AdminSeller(ctx, x.user); err != nil || admin.Seller.UserID != "u-1" {
		t.Fatalf("the linked administrator %+v %v", admin.Seller, err)
	}
	x.ok(x.executors.Reissue(ctx, anna.ID, ""))
	if v := check("111", nil); v.Refused != "reissued" {
		t.Fatalf("the old badge %+v", v)
	}
	if v := check(x.person(anna.ID).Badge, nil); v.Seller == nil || *v.Seller != (models.OneCSeller{ID: "c-1", Name: "Анна Смирнова", UserID: "u-1"}) {
		t.Fatalf("the new badge %+v", v)
	}

	// A seller of 1C turned into another type by mistake is turned back.
	card := models.ExecutorInput{Type: "courier", Name: "Анна Смирнова", StoreID: x.stores[0]}
	x.ok(x.executors.Save(ctx, anna.ID, card))
	card.Type = "seller"
	x.ok(x.executors.Save(ctx, anna.ID, card))

	// Made here before (no more): «rms-<id>» till 1C answers with the same name, the days before stay with the same person.
	made, err := x.s.AddExecutor(ctx, models.ExecutorInput{Type: "seller", Name: "Пётр Алёхин", StoreID: x.stores[0], TabNo: "15"}, "7700000015", "2026-01-01")
	x.ok(err)
	v := check(x.person(made).Badge, nil)
	if v.Seller == nil || v.Seller.UserID != "" {
		t.Fatalf("made here %+v", v)
	}
	x.ok(in(v.Seller.ID, "Пётр Алёхин"))
	x.ok(in("c-2", "петр  алехин"))
	if p := x.person(made); !p.OneC || len(p.Places) != 1 {
		t.Fatalf("linked with 1C %+v", p)
	}
	_, err = x.executors.Add(ctx, models.ExecutorInput{Type: "courier", Name: "Другой", StoreID: x.stores[0], TabNo: "15"})
	x.is(err, services.ErrConflict)

	// A blocked one does not come in; neither does a deleted one of RMS.
	x.ok(x.executors.Save(ctx, anna.ID, models.ExecutorInput{Type: "seller", Name: "Анна Смирнова", StoreID: x.stores[0], Blocked: true}))
	if v := check(x.person(anna.ID).Badge, nil); v.Refused != "blocked" {
		t.Fatalf("blocked %+v", v)
	}
	if v := check("111", &models.OneCSeller{ID: "c-1", Name: "Анна Смирнова"}); v.Refused != "blocked" {
		t.Fatalf("blocked in 1C %+v", v)
	}
	x.is(in("c-1", "Анна Смирнова"), services.ErrForbidden)
	x.is(in("rms-999999", "Удалённый"), services.ErrForbidden)
}
