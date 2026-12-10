package role

import (
	"context"
	"errors"
	"strings"
	"testing"

	"rms/internal/domain/models"
	"rms/internal/services"
	"rms/internal/storage"
)

type writeStorage struct {
	Storage
	err   error
	calls int
	last  models.RoleInput
}

func (s *writeStorage) AddRole(_ context.Context, in models.RoleInput) (int64, error) {
	s.calls++
	s.last = in
	return 1, s.err
}
func (s *writeStorage) SaveRole(_ context.Context, _ int64, in models.RoleInput) error {
	s.calls++
	s.last = in
	return s.err
}
func (s *writeStorage) UserHasApp(context.Context, int64, string) (bool, error) {
	s.calls++
	return true, s.err
}

// A role is a code of latin letters, digits and hyphens: the known codes as before and new ones.
func TestRoleNames(t *testing.T) {
	for name, valid := range map[string]bool{
		"admin": true, "orders": true, "products": true, "documents": true, "goods-receipts": true, "goods-distribution": true,
		"cash-collection": true, "manager": true, "territory": true, " orders ": true,
		"": false, "a": false, "Admin": false, "1orders": false, "two words": false, "роль": false, strings.Repeat("a", 51): false,
	} {
		t.Run(name, func(t *testing.T) {
			db := &writeStorage{}
			svc := New(db)
			_, addErr := svc.AddRole(context.Background(), models.RoleInput{Name: name})
			saveErr := svc.SaveRole(context.Background(), 1, models.RoleInput{Name: name})
			if valid {
				if addErr != nil || saveErr != nil || db.calls != 2 || db.last.Name != strings.TrimSpace(name) {
					t.Fatalf("valid name rejected: %v, %v", addErr, saveErr)
				}
			} else if !errors.Is(addErr, services.ErrInvalid) || !errors.Is(saveErr, services.ErrInvalid) || db.calls != 0 {
				t.Fatalf("invalid name reached storage: %v, %v", addErr, saveErr)
			}
		})
	}
}

// The applications of a role: the known ones, once each; the title and the description not too long.
func TestRoleApps(t *testing.T) {
	apps := func(v ...string) *[]string { return &v }
	for name, c := range map[string]struct {
		in    models.RoleInput
		valid bool
	}{
		"all":         {models.RoleInput{Name: "territory", Title: "ТУ", Apps: apps("store", "stoppers", "territory", "equipment", "sales-plans")}, true},
		"none":        {models.RoleInput{Name: "territory", Apps: apps()}, true},
		"kept":        {models.RoleInput{Name: "territory"}, true},
		"admin app":   {models.RoleInput{Name: "territory", Apps: apps("admin")}, false},
		"unknown":     {models.RoleInput{Name: "territory", Apps: apps("orders")}, false},
		"twice":       {models.RoleInput{Name: "territory", Apps: apps("stoppers", "stoppers")}, false},
		"long title":  {models.RoleInput{Name: "territory", Title: strings.Repeat("я", 101)}, false},
		"long detail": {models.RoleInput{Name: "territory", Description: strings.Repeat("я", 501)}, false},
	} {
		_, err := New(&writeStorage{}).AddRole(context.Background(), c.in)
		if c.valid != (err == nil) || !c.valid && !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	db := &writeStorage{}
	if _, err := New(db).AddRole(context.Background(), models.RoleInput{Name: "territory", Title: " Территориальный управляющий "}); err != nil || db.last.Title != "Территориальный управляющий" || db.last.Apps != nil {
		t.Fatalf("trimmed: %+v %v", db.last, err)
	}
}

// Only a known application is asked about; the admin check is the middleware's.
func TestHasApp(t *testing.T) {
	db := &writeStorage{}
	svc := New(db)
	if ok, err := svc.HasApp(context.Background(), 3, "admin"); ok || err != nil || db.calls != 0 {
		t.Fatalf("admin app: %v %v", ok, err)
	}
	if ok, err := svc.HasApp(context.Background(), 3, models.AppTerritory); !ok || err != nil || db.calls != 1 {
		t.Fatalf("territory: %v %v", ok, err)
	}
}

func TestDuplicateRoleName(t *testing.T) {
	svc := New(&writeStorage{err: storage.ErrConflict})
	if _, err := svc.AddRole(context.Background(), models.RoleInput{Name: "orders"}); !errors.Is(err, services.ErrConflict) {
		t.Fatal(err)
	}
	if err := svc.SaveRole(context.Background(), 1, models.RoleInput{Name: "orders"}); !errors.Is(err, services.ErrConflict) {
		t.Fatal(err)
	}
}
