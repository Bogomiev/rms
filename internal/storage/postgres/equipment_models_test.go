package postgres

import (
	"context"
	"errors"
	"testing"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

func TestEquipmentModels(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	list, err := s.EquipmentModels(ctx)
	if err != nil || len(list) != 18 {
		t.Fatalf("seed: %d %v", len(list), err)
	}
	types, _ := s.EquipmentTypes(ctx)
	typeID := map[string]int64{}
	for _, v := range types {
		typeID[v.Name] = v.ID
	}
	byName := map[string]models.EquipmentModel{}
	for _, v := range list {
		byName[v.Name] = v
	}
	caviar := byName["Carboma ВХСр-1,0 Икра"]
	if std := byName["Витрина холодильная — стандартная"]; !std.Standard || *std.Width != 1250 || std.Height != nil || std.Shelves != 2 ||
		caviar.Mode == nil || caviar.Mode.Set != -3 || *caviar.Mode.AlarmHi != 1 || *caviar.PassLo != -6 || *caviar.Height != 1250 ||
		byName["Polair DB107-S"].Mode != nil || byName["Полка навесная 1000"].PassLo != nil {
		t.Fatalf("seed models: %+v", byName)
	}
	if list[0].TypeID != typeID["Холодильный шкаф"] || !list[0].Standard {
		t.Fatalf("order: %+v", list[0])
	}

	w, volume, lo, hi := 600, 700, -2.0, 8.0
	in := models.EquipmentModelInput{TypeID: typeID["Холодильный шкаф"], Name: "Шкаф 600", Manufacturer: "Polair", Doors: 1, Shelves: 4, Width: &w, Volume: &volume, PassLo: &lo, PassHi: &hi,
		Mode: &models.TemperatureMode{Set: 3, Lo: 1, Hi: 5, Delay: 20}}
	id, err := s.AddEquipmentModel(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	// The inner volume is kept with the model.
	if list, err = s.EquipmentModels(ctx); err != nil {
		t.Fatal(err)
	}
	for _, v := range list {
		if v.ID == id && (v.Volume == nil || *v.Volume != 700) {
			t.Fatalf("volume: %+v", v)
		}
	}
	if _, err = s.AddEquipmentModel(ctx, models.EquipmentModelInput{TypeID: in.TypeID, Name: "шкаф 600"}); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("duplicate name: %v", err)
	}
	shelf := models.EquipmentModelInput{TypeID: typeID["Стеллаж пристенный"], Name: "Стеллаж с режимом", PassLo: &lo, PassHi: &hi}
	if _, err = s.AddEquipmentModel(ctx, shelf); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("passport for a type without cooling: %v", err)
	}
	if _, err = s.AddEquipmentModel(ctx, models.EquipmentModelInput{TypeID: 32000, Name: "Без типа"}); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("unknown type: %v", err)
	}

	// The standard model stays with its type and is not deleted alone.
	std := byName["Холодильный шкаф — стандартный"]
	if err = s.SaveEquipmentModel(ctx, std.ID, models.EquipmentModelInput{TypeID: typeID["Морозильный шкаф"], Name: std.Name}); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("standard model moved: %v", err)
	}
	if err = s.SaveEquipmentModel(ctx, std.ID, models.EquipmentModelInput{TypeID: std.TypeID, Name: std.Name, Shelves: 6, Width: &w}); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteEquipmentModel(ctx, std.ID); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("standard model deleted: %v", err)
	}

	// A new type gets its standard model; renaming renames it; a type without cooling clears the modes of its models.
	typeIn := models.EquipmentTypeInput{Name: "Камера холодильная", Class: "cool", Mode: &models.TemperatureMode{Set: 2, Lo: 0, Hi: 4, Delay: 30}, Color: "teal", Frames: 1}
	newType, err := s.AddEquipmentType(ctx, typeIn)
	if err != nil {
		t.Fatal(err)
	}
	in.TypeID, in.Name = newType, "Камера 2000"
	if _, err = s.AddEquipmentModel(ctx, in); err != nil {
		t.Fatal(err)
	}
	typeIn.Name, typeIn.Class, typeIn.Mode = "Шкаф сухой", "none", nil
	if err = s.SaveEquipmentType(ctx, newType, typeIn); err != nil {
		t.Fatal(err)
	}
	list, _ = s.EquipmentModels(ctx)
	names := map[string]models.EquipmentModel{}
	for _, v := range list {
		if v.TypeID == newType {
			names[v.Name] = v
		}
	}
	if v, ok := names["Шкаф сухой — стандартный"]; !ok || !v.Standard || names["Камера 2000"].Mode != nil || names["Камера 2000"].PassLo != nil {
		t.Fatalf("type change: %+v", names)
	}
	// A type with models of its own is not deleted; without them it goes with its standard model.
	if err = s.DeleteEquipmentType(ctx, newType); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("type with models deleted: %v", err)
	}
	if err = s.DeleteEquipmentModel(ctx, names["Камера 2000"].ID); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteEquipmentType(ctx, newType); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteEquipmentModel(ctx, id); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.EquipmentModels(ctx); len(list) != 18 {
		t.Fatalf("after cleanup: %d", len(list))
	}
}
