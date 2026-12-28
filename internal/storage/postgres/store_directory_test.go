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
	// The regions: Москва, Сочи, Уфа from the migration; a new one, a name twice, a region with stores not deleted.
	var moscow int64
	if err := s.db.QueryRow("SELECT id FROM regions WHERE name='Москва'").Scan(&moscow); err != nil {
		t.Fatal(err)
	}
	if regions, err := s.Regions(ctx); err != nil || len(regions) != 3 || regions[0].Name != "Москва" || regions[1].Name != "Сочи" || regions[2].Name != "Уфа" {
		t.Fatalf("regions: %+v %v", regions, err)
	}
	kazan, err := s.SaveRegion(ctx, models.Region{Name: "Казань"})
	if err != nil || kazan.ID == 0 {
		t.Fatalf("new region: %+v %v", kazan, err)
	}
	if _, err := s.SaveRegion(ctx, models.Region{Name: "Сочи"}); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("same region: %v", err)
	}
	if renamed, err := s.SaveRegion(ctx, models.Region{ID: kazan.ID, Name: "Казань-2"}); err != nil || renamed.Name != "Казань-2" {
		t.Fatalf("renamed: %+v %v", renamed, err)
	}
	if err := s.DeleteRegion(ctx, kazan.ID); err != nil {
		t.Fatal(err)
	}
	hours := models.StoreHours{{"10:00", "22:00"}, {"10:00", "22:00"}, {"10:00", "22:00"}, {"10:00", "22:00"}, {"10:00", "22:00"}, {"11:00", "20:00"}, nil}
	days := []models.StoreSpecialDay{{Day: "2026-12-31", Open: true, Opens: "10:00", Closes: "18:00", Reason: "Предновогодний"}, {Day: "2027-01-01", Reason: "Новый год"}}
	if err := s.PatchStores(ctx, []string{a}, models.StorePatch{Status: str("opening"), StatusDate: str("2026-12-20"), Format: str("ikor"), Region: id(moscow),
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
		got.Region == nil || *got.Region != moscow || got.TU == nil || *got.TU != tu || got.Owner == nil || *got.Owner != owner.ID || !reflect.DeepEqual(got.Hours, &hours) {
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
	testing := true
	if err := s.PatchStores(ctx, []string{b}, models.StorePatch{Testing: &testing}); err != nil {
		t.Fatal(err)
	}
	if v, err := s.DirectoryStores(ctx, []string{a, b}); err != nil || !v[0].Testing || v[1].Testing {
		t.Fatalf("testing %+v %v", v, err)
	}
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

// Migration 036 moves the regions given as text to the directory: the Moscow region to Москва, the Krasnodar
// territory to Сочи, any other one to a region of its own; a store without a region stays without.
func TestMigration036Regions(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	// The state just before 036: the region as text.
	if _, err := s.db.ExecContext(ctx, `ALTER TABLE stores DROP COLUMN region_id; DROP TABLE technician_regions; DROP TABLE regions;
 ALTER TABLE stores ADD COLUMN region TEXT NOT NULL DEFAULT '' CHECK (char_length(region) <= 100);
 DELETE FROM schema_migrations WHERE version='036_regions.sql';
 INSERT INTO stores(id,code,name,address,region) VALUES
 ('00000000-0000-0000-0000-0000000000d1','1','Москва','','Москва'),('00000000-0000-0000-0000-0000000000d2','2','Химки','','Московская область'),
 ('00000000-0000-0000-0000-0000000000d3','3','Сочи','',' Краснодарский край'),('00000000-0000-0000-0000-0000000000d4','4','Питер','','Санкт-Петербург'),
 ('00000000-0000-0000-0000-0000000000d5','5','Без региона','','')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, s.db); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	rows, err := s.db.QueryContext(ctx, `SELECT s.code,COALESCE(r.name,'') FROM stores s LEFT JOIN regions r ON r.id=s.region_id WHERE s.code IN ('1','2','3','4','5')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var code, region string
		if err := rows.Scan(&code, &region); err != nil {
			t.Fatal(err)
		}
		got[code] = region
	}
	if want := map[string]string{"1": "Москва", "2": "Москва", "3": "Сочи", "4": "Санкт-Петербург", "5": ""}; !reflect.DeepEqual(got, want) {
		t.Fatalf("regions of the stores: %v", got)
	}
	regions, err := s.Regions(ctx)
	if err != nil || len(regions) != 4 {
		t.Fatalf("regions: %+v %v", regions, err)
	}
}
