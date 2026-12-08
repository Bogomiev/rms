package storedir

import (
	"context"
	"errors"
	"testing"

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
		"all":            {[]string{store}, models.StorePatch{SalePointTag: str("x"), Status: str("arch"), StatusDate: str("2026-08-31"), Format: str("ikor"), Region: str(" Москва "), TU: id(3), Owner: id(0), Hours: hrs("09:00", "21:00"), SpecialDays: days(models.StoreSpecialDay{Day: "2026-12-31", Open: true, Opens: "10:00", Closes: "18:00"})}, true},
		"clear":          {[]string{store}, models.StorePatch{StatusDate: str(""), Format: str(""), Region: str(""), Hours: &models.StoreHours{}}, true},
		"no stores":      {nil, models.StorePatch{Format: str("ikor")}, false},
		"bad store":      {[]string{"x"}, models.StorePatch{}, false},
		"same store":     {[]string{store, store}, models.StorePatch{}, false},
		"status":         {[]string{store}, models.StorePatch{Status: str("closed")}, false},
		"format":         {[]string{store}, models.StorePatch{Format: str("fish")}, false},
		"region":         {[]string{store}, models.StorePatch{Region: str("Тверь")}, false},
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
	// A closed special day keeps no times; the region is trimmed.
	f := &fakeStorage{}
	if _, err := New(f).PatchStores(context.Background(), []string{store}, models.StorePatch{Region: str(" Москва "), SpecialDays: days(models.StoreSpecialDay{Day: "2027-01-01", Opens: "10:00", Closes: "18:00", Reason: " Новый год "})}); err != nil {
		t.Fatal(err)
	}
	if d := (*f.patch.SpecialDays)[0]; d.Opens != "" || d.Closes != "" || d.Reason != "Новый год" || *f.patch.Region != "Москва" {
		t.Fatalf("normalized: %+v %q", d, *f.patch.Region)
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
