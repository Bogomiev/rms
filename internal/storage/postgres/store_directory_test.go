package postgres

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/storage"
)

// The directory keeps what the administration adds to a store: 1C updating the store does not touch it, a group change
// changes only the fields given, the special days are replaced; an owner a store has is not deleted.
func TestStoreDirectory(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const a, b, closed = "00000000-0000-0000-0000-0000000000c1", "00000000-0000-0000-0000-0000000000c2", "00000000-0000-0000-0000-0000000000c3"
	if _, err := s.db.Exec(`INSERT INTO stores(id,code,name,address,sale_point_tag) VALUES($1,'10002','02_Арбат','Арбат','tag-a'),($2,'10001','01_Тверская','',''),($3,'8061','ЯЯЯ_8061_Куусинена','','')`, a, b, closed); err != nil {
		t.Fatal(err)
	}
	// The migration archives the stores closed in 1C; the test stores come after it, the same rule by hand.
	if _, err := s.db.Exec(`UPDATE stores SET status='arch' WHERE name ~ '^\s*[Яя]{3}'`); err != nil {
		t.Fatal(err)
	}
	var tu int64
	if err := s.db.QueryRow(`INSERT INTO users(name,user_token,password) VALUES('Иванова Анна','tu-dir','x') RETURNING id`).Scan(&tu); err != nil {
		t.Fatal(err)
	}
	owner, err := s.SaveStoreOwner(ctx, models.StoreOwner{Name: "ИП Карпов", LegalEntity: "договор № 14", Franchise: true})
	if err != nil || owner.ID == 0 {
		t.Fatalf("owner %+v %v", owner, err)
	}
	if _, err := s.SaveStoreOwner(ctx, models.StoreOwner{Name: "ИП Карпов"}); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("same name: %v", err)
	}

	str := func(v string) *string { return &v }
	id := func(v int64) *int64 { return &v }
	hours := models.StoreHours{{"10:00", "22:00"}, {"10:00", "22:00"}, {"10:00", "22:00"}, {"10:00", "22:00"}, {"10:00", "22:00"}, {"11:00", "20:00"}, nil}
	days := []models.StoreSpecialDay{{Day: "2026-12-31", Open: true, Opens: "10:00", Closes: "18:00", Reason: "Предновогодний"}, {Day: "2027-01-01", Reason: "Новый год"}}
	if err := s.PatchStores(ctx, []string{a}, models.StorePatch{Status: str("opening"), StatusDate: str("2026-12-20"), Format: str("ikor"), Region: str("Москва"),
		TU: id(tu), Owner: id(owner.ID), Hours: &hours, SpecialDays: &days}); err != nil {
		t.Fatal(err)
	}
	// 1C changes the store: the columns of the administration stay.
	if _, err := s.UpdateStore(ctx, &models.Store{ID: uuid.MustParse(a), Code: "10002", Name: "02_Арбат новый", Address: "Арбат, 24"}); err != nil {
		t.Fatal(err)
	}
	// A group change: only the format of both; the status «on» clears the date.
	if err := s.PatchStores(ctx, []string{a, b}, models.StorePatch{Format: str("dobro")}); err != nil {
		t.Fatal(err)
	}
	d, err := s.StoreDirectory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]models.DirectoryStore{}
	for _, v := range d.Stores {
		byID[v.ID.String()] = v
	}
	got := byID[a]
	if got.Name != "02_Арбат новый" || got.SalePointTag != "tag-a" || got.Status != "opening" || got.StatusDate != "2026-12-20" || got.Format != "dobro" ||
		got.Region != "Москва" || got.TU == nil || *got.TU != tu || got.Owner == nil || *got.Owner != owner.ID || !reflect.DeepEqual(got.Hours, &hours) {
		t.Fatalf("store a: %+v", got)
	}
	if len(got.SpecialDays) != 2 || got.SpecialDays[0] != days[0] || got.SpecialDays[1] != (models.StoreSpecialDay{Day: "2027-01-01", Reason: "Новый год"}) {
		t.Fatalf("special days: %+v", got.SpecialDays)
	}
	if other := byID[b]; other.Format != "dobro" || other.Status != "on" || other.TU != nil || other.Hours != nil || len(other.SpecialDays) != 0 {
		t.Fatalf("store b: %+v", other)
	}
	if byID[closed].Status != "arch" {
		t.Fatalf("closed store: %+v", byID[closed])
	}
	if len(d.Owners) != 1 || len(d.Users) == 0 {
		t.Fatalf("owners %+v users %d", d.Owners, len(d.Users))
	}

	// Clearing: the status «on» clears the date, 0 clears the manager and the owner, all the days off — no hours.
	empty := models.StoreHours{}
	none := []models.StoreSpecialDay{}
	if err := s.PatchStores(ctx, []string{a}, models.StorePatch{Status: str("on"), TU: id(0), Owner: id(0), Hours: &empty, SpecialDays: &none}); err != nil {
		t.Fatal(err)
	}
	list, err := s.DirectoryStores(ctx, []string{a})
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if v := list[0]; v.StatusDate != "" || v.TU != nil || v.Owner != nil || v.Hours != nil || len(v.SpecialDays) != 0 {
		t.Fatalf("cleared: %+v", v)
	}

	// A user or an owner that is not there, a store that is not there.
	if err := s.PatchStores(ctx, []string{a}, models.StorePatch{TU: id(999999)}); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("missing user: %v", err)
	}
	if err := s.PatchStores(ctx, []string{a, "00000000-0000-0000-0000-0000000000c9"}, models.StorePatch{Format: str("ikor")}); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("missing store: %v", err)
	}

	// An owner a store has is not deleted.
	if err := s.PatchStores(ctx, []string{b}, models.StorePatch{Owner: id(owner.ID)}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteStoreOwner(ctx, owner.ID); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("delete used owner: %v", err)
	}
	if err := s.PatchStores(ctx, []string{b}, models.StorePatch{Owner: id(0)}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteStoreOwner(ctx, owner.ID); err != nil {
		t.Fatal(err)
	}
}
