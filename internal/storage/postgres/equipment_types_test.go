package postgres

import (
	"context"
	"errors"
	"slices"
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

	// The allowed types of a group are set by hand: a type that does not suit the conditions by its temperature mode
	// may be allowed too (the page marks it), and the default type becomes allowed. «Охлаждённая гастрономия» 0…+6
	// suits 2…6, «Икра» −6…0 does not.
	gastro, caviar := groups[1], groups[0]
	in := func(g models.StorageGroup, typeID int64) models.StorageGroupInput {
		return models.StorageGroupInput{Name: g.Name, Note: g.Note, Icon: g.Icon, TempMin: g.TempMin, TempMax: g.TempMax, DefaultTypeID: &typeID}
	}
	if err = s.SaveStorageGroup(ctx, gastro.ID, in(gastro, id)); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveStorageGroup(ctx, caviar.ID, in(caviar, id)); err != nil {
		t.Fatalf("a type allowed by hand: %v", err)
	}
	allowed := func(groupID int64) []int64 {
		gs, _ := s.StorageGroups(ctx)
		for _, g := range gs {
			if g.ID == groupID {
				return g.TypeIDs
			}
		}
		return nil
	}
	if !slices.Contains(allowed(caviar.ID), id) || !slices.Contains(allowed(gastro.ID), id) {
		t.Fatalf("the default type is allowed: %v %v", allowed(caviar.ID), allowed(gastro.ID))
	}
	// The allowed types replace the ones before (the default type stays allowed).
	keep := in(caviar, id)
	keep.TypeIDs = &[]int64{}
	if err = s.SaveStorageGroup(ctx, caviar.ID, keep); err != nil || !slices.Equal(allowed(caviar.ID), []int64{id}) {
		t.Fatalf("allowed types replaced: %v %v", allowed(caviar.ID), err)
	}
	shelf := byName["Полка навесная"]
	if _, err = s.AddStorageGroup(ctx, models.StorageGroupInput{Name: "Новая", Icon: "bag", DefaultTypeID: &shelf}); err != nil {
		t.Fatal(err)
	}
	// Only trade equipment is allowed for a group: furniture is not.
	desk, err := s.AddEquipmentType(ctx, models.EquipmentTypeInput{Name: "Стол", Kind: "furniture", Class: "none", Color: "gray", Frames: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SaveStorageGroup(ctx, groups[4].ID, in(groups[4], desk)); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("furniture as a default type: %v", err)
	}
	dry := in(groups[4], shelf)
	dry.TypeIDs = &[]int64{shelf, desk}
	if err = s.SaveStorageGroup(ctx, groups[4].ID, dry); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("furniture allowed for a group: %v", err)
	}
	// The groups of a type are set with the type; a type that turns into another kind loses them and its defaults.
	gt := cold
	gt.GroupIDs = &[]int64{gastro.ID, groups[3].ID}
	if err = s.SaveEquipmentType(ctx, id, gt); err != nil || !slices.Contains(allowed(groups[3].ID), id) || slices.Contains(allowed(caviar.ID), id) {
		t.Fatalf("groups of a type: %v %v %v", err, allowed(groups[3].ID), allowed(caviar.ID))
	}
	if gs, _ := s.StorageGroups(ctx); gs[0].DefaultTypeID != nil || gs[1].DefaultTypeID == nil || *gs[1].DefaultTypeID != id {
		t.Fatalf("a group that lost the type loses its default: %+v", gs[:2])
	}
	types, _ = s.EquipmentTypes(ctx)
	if v := types[len(types)-1]; v.ID != desk || v.Kind != "furniture" {
		t.Fatalf("kind: %+v", v)
	}
	// The icon of a type is of one of its groups, chosen by hand; a group the type lost is no longer its icon.
	iconOf := func() *int64 {
		types, _ := s.EquipmentTypes(ctx)
		for _, v := range types {
			if v.ID == id {
				return v.IconGroupID
			}
		}
		return nil
	}
	if iconOf() != nil {
		t.Fatal("an icon by default")
	}
	icon := groups[3].ID
	gt.IconGroupID = &icon
	if err = s.SaveEquipmentType(ctx, id, gt); err != nil || iconOf() == nil || *iconOf() != icon {
		t.Fatalf("icon group: %v %v", err, iconOf())
	}
	gt.GroupIDs = &[]int64{gastro.ID}
	if err = s.SaveEquipmentType(ctx, id, gt); err != nil || iconOf() != nil {
		t.Fatalf("icon of a lost group: %v %v", err, iconOf())
	}
	unknown := int64(32000)
	gt.IconGroupID = &unknown
	if err = s.SaveEquipmentType(ctx, id, gt); err == nil {
		t.Fatal("an unknown icon group")
	}

	cold.Mode = nil
	cold.Class = "none"
	if err = s.SaveEquipmentType(ctx, id, cold); err != nil {
		t.Fatal(err)
	}
	types, _ = s.EquipmentTypes(ctx)
	if v := types[len(types)-2]; v.ID != id || v.Mode != nil || v.Code != "КМ" || v.Hint != "Снимать от входа" || v.Frames != 3 {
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
