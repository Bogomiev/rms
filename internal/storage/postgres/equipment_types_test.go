package postgres

import (
	"context"
	"errors"
	"testing"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

func TestEquipmentTypes(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	types, err := s.EquipmentTypes(ctx)
	if err != nil || len(types) != 8 || types[0].Name != "Холодильный шкаф" || types[0].Mode == nil || types[0].Mode.Set != 2 || *types[0].Mode.AlarmLo != -2 ||
		types[1].Mode.AlarmLo != nil || types[5].Mode != nil || types[5].Class != "none" || types[0].Color != "teal" || types[0].Frames != 2 {
		t.Fatalf("seed: %+v %v", types, err)
	}
	// The seeded groups have suitable default types.
	groups, _ := s.StorageGroups(ctx)
	byName := map[string]int64{}
	for _, v := range types {
		byName[v.Name] = v.ID
	}
	if *groups[0].DefaultTypeID != byName["Витрина для икры"] || *groups[4].DefaultTypeID != byName["Стеллаж пристенный"] {
		t.Fatalf("group defaults: %+v", groups)
	}

	hi := 9.0
	cold := models.EquipmentTypeInput{Name: "Камера", Class: "cool", Mode: &models.TemperatureMode{Set: 4, Lo: 2, Hi: 6, AlarmHi: &hi, Delay: 10}, Code: "КМ", Color: "orange", Frames: 3, Hint: "Снимать от входа"}
	id, err := s.AddEquipmentType(ctx, cold)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddEquipmentType(ctx, models.EquipmentTypeInput{Name: "камера", Class: "none", Color: "gray", Frames: 1}); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("duplicate name: %v", err)
	}
	if _, err = s.AddEquipmentType(ctx, models.EquipmentTypeInput{Name: "Без режима", Class: "cool", Color: "gray", Frames: 1}); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("cooled type without a mode: %v", err)
	}

	// A group takes only a suitable default type: «Охлаждённая гастрономия» 0…+6 takes 2…6, «Икра» −6…0 does not.
	gastro, caviar := groups[1], groups[0]
	in := func(g models.StorageGroup, typeID int64) models.StorageGroupInput {
		return models.StorageGroupInput{Name: g.Name, Note: g.Note, Icon: g.Icon, TempMin: g.TempMin, TempMax: g.TempMax, DefaultTypeID: &typeID}
	}
	if err = s.SaveStorageGroup(ctx, gastro.ID, in(gastro, id)); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveStorageGroup(ctx, caviar.ID, in(caviar, id)); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("unsuitable type: %v", err)
	}
	if err = s.SaveStorageGroup(ctx, groups[4].ID, in(groups[4], id)); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("cooled type for a dry group: %v", err)
	}
	shelf := byName["Полка навесная"]
	if _, err = s.AddStorageGroup(ctx, models.StorageGroupInput{Name: "Новая", Icon: "bag", DefaultTypeID: &shelf}); err != nil {
		t.Fatal(err)
	}

	cold.Mode = nil
	cold.Class = "none"
	if err = s.SaveEquipmentType(ctx, id, cold); err != nil {
		t.Fatal(err)
	}
	types, _ = s.EquipmentTypes(ctx)
	if v := types[len(types)-1]; v.ID != id || v.Mode != nil || v.Code != "КМ" || v.Hint != "Снимать от входа" || v.Frames != 3 {
		t.Fatalf("saved: %+v", v)
	}
	// Deleting a type leaves the groups without a default type.
	if err = s.DeleteEquipmentType(ctx, id); err != nil {
		t.Fatal(err)
	}
	groups, _ = s.StorageGroups(ctx)
	if groups[1].DefaultTypeID != nil {
		t.Fatalf("after delete: %+v", groups[1])
	}
	if err = s.DeleteEquipmentType(ctx, id); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}
