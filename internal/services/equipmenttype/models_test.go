package equipmenttype

import (
	"context"
	"errors"
	"testing"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type modelStub struct {
	ModelStorage
	saved models.EquipmentModelInput
}

func (s *modelStub) AddEquipmentModel(_ context.Context, in models.EquipmentModelInput) (int64, error) {
	s.saved = in
	return 9, nil
}

func TestModelValidation(t *testing.T) {
	st := &modelStub{}
	s := NewModels(st)
	ctx := context.Background()
	f := func(v float64) *float64 { return &v }
	n := func(v int) *int { return &v }
	base := models.EquipmentModelInput{TypeID: 1, Name: "Briskly 8", Doors: 1, Shelves: 6, Width: n(600)}
	with := func(change func(*models.EquipmentModelInput)) models.EquipmentModelInput { v := base; change(&v); return v }
	for _, in := range []models.EquipmentModelInput{
		with(func(v *models.EquipmentModelInput) { v.TypeID = 0 }),
		with(func(v *models.EquipmentModelInput) { v.Name = " " }),
		with(func(v *models.EquipmentModelInput) { v.Doors = -1 }),
		with(func(v *models.EquipmentModelInput) { v.Shelves = 51 }),
		with(func(v *models.EquipmentModelInput) { v.Height = n(0) }),
		with(func(v *models.EquipmentModelInput) { v.Volume = n(0) }),
		with(func(v *models.EquipmentModelInput) { v.Volume = n(100001) }),
		with(func(v *models.EquipmentModelInput) { v.PassLo = f(1) }),
		with(func(v *models.EquipmentModelInput) { v.PassLo, v.PassHi = f(10), f(1) }),
		with(func(v *models.EquipmentModelInput) { v.Mode = &models.TemperatureMode{Set: 9, Lo: 0, Hi: 4} }),
	} {
		if _, err := s.AddEquipmentModel(ctx, in); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%+v accepted: %v", in, err)
		}
	}
	got, err := s.AddEquipmentModel(ctx, with(func(v *models.EquipmentModelInput) { v.Name = " Briskly 8 "; v.Manufacturer = " Briskly "; v.PassLo, v.PassHi = f(1), f(10) }))
	if err != nil || got.ID != 9 || st.saved.Name != "Briskly 8" || st.saved.Manufacturer != "Briskly" {
		t.Fatalf("%+v %+v %v", got, st.saved, err)
	}
}
