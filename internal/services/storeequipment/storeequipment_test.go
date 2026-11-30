package storeequipment

import (
	"context"
	"errors"
	"testing"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type stub struct {
	Storage
	added models.StoreEquipmentInput
	store string
}

func (s *stub) AddStoreEquipment(_ context.Context, in models.StoreEquipmentInput) (models.StoreEquipment, error) {
	s.added = in
	return models.StoreEquipment{ID: 1}, nil
}
func (s *stub) StoreEquipment(_ context.Context, store string) ([]models.StoreEquipment, error) {
	s.store = store
	return nil, nil
}

func TestValidation(t *testing.T) {
	st := &stub{}
	s := New(st)
	ctx := context.Background()
	n := func(v int) *int { return &v }
	long := func(k int) string {
		b := make([]rune, k)
		for i := range b {
			b[i] = 'я'
		}
		return string(b)
	}
	base := models.StoreEquipmentInput{StoreID: "018E166F-4220-11F1-95F7-00155D1A2B22", ModelID: 3, Shelves: n(4), InvNo: " ОС-1 ", Place: " У кассы "}
	with := func(change func(*models.StoreEquipmentInput)) models.StoreEquipmentInput {
		v := base
		change(&v)
		return v
	}
	for i, in := range []models.StoreEquipmentInput{
		with(func(v *models.StoreEquipmentInput) { v.StoreID = "" }),
		with(func(v *models.StoreEquipmentInput) { v.StoreID = "00000000-0000-0000-0000-000000000000" }),
		with(func(v *models.StoreEquipmentInput) { v.ModelID = 0 }),
		with(func(v *models.StoreEquipmentInput) { v.Shelves = n(0) }),
		with(func(v *models.StoreEquipmentInput) { v.Shelves = n(51) }),
		with(func(v *models.StoreEquipmentInput) { v.InvNo = long(41) }),
		with(func(v *models.StoreEquipmentInput) { v.Place = long(101) }),
	} {
		if _, err := s.AddStoreEquipment(ctx, in); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if _, err := s.AddStoreEquipment(ctx, with(func(v *models.StoreEquipmentInput) { v.Shelves = nil; v.InvNo = long(40); v.Place = long(100) })); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddStoreEquipment(ctx, base); err != nil {
		t.Fatal(err)
	}
	if st.added.StoreID != "018e166f-4220-11f1-95f7-00155d1a2b22" || st.added.InvNo != "ОС-1" || st.added.Place != "У кассы" {
		t.Fatalf("normalized: %+v", st.added)
	}
	if _, err := s.StoreEquipment(ctx, "bad"); !errors.Is(err, services.ErrInvalid) {
		t.Fatalf("bad store: %v", err)
	}
	if _, err := s.StoreEquipment(ctx, base.StoreID); err != nil || st.store != "018e166f-4220-11f1-95f7-00155d1a2b22" {
		t.Fatalf("store: %q %v", st.store, err)
	}
	if err := s.SaveStoreEquipment(ctx, 0, base); !errors.Is(err, services.ErrInvalid) {
		t.Fatalf("save id: %v", err)
	}
	if err := s.DeleteStoreEquipment(ctx, -1); !errors.Is(err, services.ErrInvalid) {
		t.Fatalf("delete id: %v", err)
	}
}
