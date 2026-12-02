package equipmenttype

import (
	"context"
	"errors"
	"testing"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type stub struct {
	Storage
	saved models.EquipmentTypeInput
}

func (s *stub) AddEquipmentType(_ context.Context, in models.EquipmentTypeInput) (int64, error) {
	s.saved = in
	return 3, nil
}

func TestValidation(t *testing.T) {
	st := &stub{}
	s := New(st)
	ctx := context.Background()
	f := func(v float64) *float64 { return &v }
	mode := func(m models.TemperatureMode) *models.TemperatureMode { return &m }
	good := models.TemperatureMode{Set: 2, Lo: 0, Hi: 4, AlarmLo: f(-2), AlarmHi: f(6), Delay: 30}
	base := models.EquipmentTypeInput{Name: "Шкаф", Class: "cool", Mode: mode(good), Color: "teal", Frames: 2}
	with := func(change func(*models.EquipmentTypeInput)) models.EquipmentTypeInput { v := base; change(&v); return v }
	for _, in := range []models.EquipmentTypeInput{
		with(func(v *models.EquipmentTypeInput) { v.Name = " " }),
		with(func(v *models.EquipmentTypeInput) { v.Class = "hot" }),
		with(func(v *models.EquipmentTypeInput) { v.Color = "black" }),
		with(func(v *models.EquipmentTypeInput) { v.Frames = 0 }),
		with(func(v *models.EquipmentTypeInput) { v.Frames = 7 }),
		with(func(v *models.EquipmentTypeInput) { v.Code = "АБВГ" }),
		with(func(v *models.EquipmentTypeInput) { v.Mode = nil }),
		with(func(v *models.EquipmentTypeInput) { v.Class = "none" }),
		with(func(v *models.EquipmentTypeInput) { m := good; m.Lo, m.Hi = 4, 0; v.Mode = &m }),
		with(func(v *models.EquipmentTypeInput) { m := good; m.Set = 5; v.Mode = &m }),
		with(func(v *models.EquipmentTypeInput) { m := good; m.AlarmLo = f(0); v.Mode = &m }),
		with(func(v *models.EquipmentTypeInput) { m := good; m.AlarmHi = f(4); v.Mode = &m }),
		with(func(v *models.EquipmentTypeInput) { m := good; m.Delay = -1; v.Mode = &m }),
		with(func(v *models.EquipmentTypeInput) { m := good; m.Lo = -0.25; v.Mode = &m }),
		// Only trade equipment has a temperature mode and storage groups; the groups are positive, each once.
		with(func(v *models.EquipmentTypeInput) { v.Kind = "furniture" }),
		with(func(v *models.EquipmentTypeInput) { v.Kind = "car" }),
		with(func(v *models.EquipmentTypeInput) { v.Kind, v.Class, v.Mode, v.GroupIDs = "other", "none", nil, &[]int64{1} }),
		with(func(v *models.EquipmentTypeInput) { v.GroupIDs = &[]int64{1, 1} }),
		with(func(v *models.EquipmentTypeInput) { v.GroupIDs = &[]int64{0} }),
	} {
		if _, err := s.AddEquipmentType(ctx, in); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%+v accepted: %v", in, err)
		}
	}
	got, err := s.AddEquipmentType(ctx, with(func(v *models.EquipmentTypeInput) { v.Name = " Шкаф "; v.Code = " Ш1 "; v.Hint = " сверху " }))
	if err != nil || got.ID != 3 || st.saved.Name != "Шкаф" || st.saved.Code != "Ш1" || st.saved.Hint != "сверху" {
		t.Fatalf("%+v %+v %v", got, st.saved, err)
	}
	if _, err = s.AddEquipmentType(ctx, models.EquipmentTypeInput{Name: "Стеллаж", Class: "none", Color: "gray", Frames: 1}); err != nil || st.saved.Kind != "trade" {
		t.Fatalf("no kind is trade equipment: %v %q", err, st.saved.Kind)
	}
	if _, err = s.AddEquipmentType(ctx, models.EquipmentTypeInput{Name: "Стол", Kind: "furniture", Class: "none", Color: "gray", Frames: 1, GroupIDs: &[]int64{}}); err != nil {
		t.Fatal(err)
	}
	m := good
	m.AlarmLo, m.AlarmHi = nil, nil
	if _, err = s.AddEquipmentType(ctx, with(func(v *models.EquipmentTypeInput) { v.Mode = &m })); err != nil {
		t.Fatal("no alarm thresholds:", err)
	}
}
