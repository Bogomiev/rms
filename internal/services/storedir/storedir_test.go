package storedir

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/services"
)

type fakeStorage struct {
	Storage
	patched []string
	patch   models.StorePatch
}

func (f *fakeStorage) PatchStores(_ context.Context, ids []string, p models.StorePatch) error {
	f.patched, f.patch = ids, p
	return nil
}
func (f *fakeStorage) DirectoryStores(context.Context, []string) ([]models.DirectoryStore, error) {
	return []models.DirectoryStore{{}}, nil
}
func (f *fakeStorage) SaveStoreOwner(_ context.Context, v models.StoreOwner) (models.StoreOwner, error) {
	return v, nil
}

const store = "00000000-0000-0000-0000-0000000000c1"

// The service lets through only valid changes: the known statuses, formats and regions, a date, the opening before the
// closing, a special day once.
func TestPatchStoresValidation(t *testing.T) {
	str := func(v string) *string { return &v }
	id := func(v int64) *int64 { return &v }
	hrs := func(o, c string) *models.StoreHours { return &models.StoreHours{{o, c}} }
	days := func(v ...models.StoreSpecialDay) *[]models.StoreSpecialDay { return &v }
	for name, c := range map[string]struct {
		ids []string
		p   models.StorePatch
		ok  bool
	}{
		"all":            {[]string{store}, models.StorePatch{SalePointTag: str("x"), Status: str("arch"), StatusDate: str("2026-08-31"), Format: str("ikor"), Region: id(2), TU: id(3), Owner: id(0), Hours: hrs("09:00", "21:00"), SpecialDays: days(models.StoreSpecialDay{Day: "2026-12-31", Open: true, Opens: "10:00", Closes: "18:00"})}, true},
		"clear":          {[]string{store}, models.StorePatch{StatusDate: str(""), Format: str(""), Region: id(0), Hours: &models.StoreHours{}}, true},
		"no stores":      {nil, models.StorePatch{Format: str("ikor")}, false},
		"bad store":      {[]string{"x"}, models.StorePatch{}, false},
		"same store":     {[]string{store, store}, models.StorePatch{}, false},
		"status":         {[]string{store}, models.StorePatch{Status: str("closed")}, false},
		"format":         {[]string{store}, models.StorePatch{Format: str("fish")}, false},
		"region":         {[]string{store}, models.StorePatch{Region: id(-1)}, false},
		"date":           {[]string{store}, models.StorePatch{StatusDate: str("31.08.2026")}, false},
		"tu":             {[]string{store}, models.StorePatch{TU: id(-1)}, false},
		"opens late":     {[]string{store}, models.StorePatch{Hours: hrs("22:00", "10:00")}, false},
		"bad time":       {[]string{store}, models.StorePatch{Hours: hrs("9:00", "21:00")}, false},
		"day twice":      {[]string{store}, models.StorePatch{SpecialDays: days(models.StoreSpecialDay{Day: "2026-12-31"}, models.StoreSpecialDay{Day: "2026-12-31"})}, false},
		"day no date":    {[]string{store}, models.StorePatch{SpecialDays: days(models.StoreSpecialDay{})}, false},
		"day open times": {[]string{store}, models.StorePatch{SpecialDays: days(models.StoreSpecialDay{Day: "2026-12-31", Open: true})}, false},
	} {
		f := &fakeStorage{}
		_, err := New(f).PatchStores(context.Background(), c.ids, c.p)
		if c.ok && err != nil || !c.ok && !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// A closed special day keeps no times.
	f := &fakeStorage{}
	if _, err := New(f).PatchStores(context.Background(), []string{store}, models.StorePatch{SpecialDays: days(models.StoreSpecialDay{Day: "2027-01-01", Opens: "10:00", Closes: "18:00", Reason: " Новый год "})}); err != nil {
		t.Fatal(err)
	}
	if d := (*f.patch.SpecialDays)[0]; d.Opens != "" || d.Closes != "" || d.Reason != "Новый год" {
		t.Fatalf("normalized: %+v", d)
	}
}

func TestSaveOwnerValidation(t *testing.T) {
	s := New(&fakeStorage{})
	if _, err := s.SaveOwner(context.Background(), models.StoreOwner{Name: "  "}); !errors.Is(err, services.ErrInvalid) {
		t.Fatalf("empty name: %v", err)
	}
	v, err := s.SaveOwner(context.Background(), models.StoreOwner{Name: " ООО «Северный улов» ", Franchise: true})
	if err != nil || v.Name != "ООО «Северный улов»" {
		t.Fatalf("%+v %v", v, err)
	}
}

type cardStorage struct{ fakeStorage }

func (f *cardStorage) StoreDirectory(context.Context) (models.StoreDirectory, error) {
	var st models.DirectoryStore
	st.ID = uuid.MustParse(store)
	return models.StoreDirectory{Stores: []models.DirectoryStore{st}, Owners: []models.StoreOwner{{ID: 1}}, Regions: []models.Region{{ID: 2}}, Users: []models.StoreDirectoryUser{{ID: 3}}}, nil
}

// The card of a store («АРМ ТУ»): the store with the lists to choose from; an unknown store is not found. A change from
// the card keeps the sale point tag (of the administration) and is checked as the directory.
func TestStoreCard(t *testing.T) {
	f := &cardStorage{}
	s := New(f)
	c, err := s.Card(context.Background(), store)
	if err != nil || c.Store.ID.String() != store || len(c.Owners) != 1 || len(c.Regions) != 1 || len(c.Users) != 1 {
		t.Fatalf("card: %+v %v", c, err)
	}
	for _, id := range []string{"00000000-0000-0000-0000-0000000000c2", "x", ""} {
		if _, err = s.Card(context.Background(), id); !errors.Is(err, services.ErrNotFound) {
			t.Fatalf("card %q: %v", id, err)
		}
	}
	tag, format := "x", "ikor"
	if _, err = s.PatchCard(context.Background(), store, models.StorePatch{SalePointTag: &tag, Format: &format}); err != nil {
		t.Fatal(err)
	}
	if f.patch.SalePointTag != nil || f.patch.Format == nil || *f.patch.Format != "ikor" || len(f.patched) != 1 || f.patched[0] != store {
		t.Fatalf("patch: %+v %v", f.patch, f.patched)
	}
	bad := "fish"
	if _, err = s.PatchCard(context.Background(), store, models.StorePatch{Format: &bad}); !errors.Is(err, services.ErrInvalid) {
		t.Fatalf("bad patch: %v", err)
	}
}
