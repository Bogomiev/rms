package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/storage"
)

func TestStoreEquipment(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const store, other = "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002"
	if _, err := s.db.Exec(`INSERT INTO stores(id,code,name,address) VALUES($1,'002','Вторая',''),($2,'001','Первая','Адрес')`, other, store); err != nil {
		t.Fatal(err)
	}
	list, _ := s.EquipmentModels(ctx)
	types, _ := s.EquipmentTypes(ctx)
	typeID := map[string]int64{}
	for _, v := range types {
		typeID[v.Name] = v.ID
	}
	model := map[string]models.EquipmentModel{}
	for _, v := range list {
		model[v.Name] = v
	}
	fridge, fridge2, freezer := model["Холодильный шкаф — стандартный"], model["Briskly 11 Bar"], model["Морозильный шкаф — стандартный"]
	if fridge2.TypeID != fridge.TypeID || freezer.TypeID == fridge.TypeID {
		t.Fatalf("seed models: %+v %+v %+v", fridge, fridge2, freezer)
	}

	// Units are numbered within their type in the store.
	add := func(in models.StoreEquipmentInput) models.StoreEquipment {
		t.Helper()
		v, err := s.AddStoreEquipment(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	shelves := 4
	a := add(models.StoreEquipmentInput{StoreID: store, ModelID: fridge.ID, InvNo: "ОС-1", Place: "У кассы", Shelves: &shelves})
	b := add(models.StoreEquipmentInput{StoreID: store, ModelID: fridge2.ID})
	c := add(models.StoreEquipmentInput{StoreID: store, ModelID: freezer.ID})
	d := add(models.StoreEquipmentInput{StoreID: other, ModelID: fridge.ID})
	if a.No != 1 || b.No != 2 || c.No != 1 || d.No != 1 || a.TypeID != fridge.TypeID || *a.Shelves != 4 || a.Place != "У кассы" || b.Shelves != nil {
		t.Fatalf("numbers: %+v %+v %+v %+v", a, b, c, d)
	}
	// A deleted unit leaves a gap: the numbers of the others stay.
	if err := s.DeleteStoreEquipment(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if e := add(models.StoreEquipmentInput{StoreID: store, ModelID: fridge.ID}); e.No != 3 {
		t.Fatalf("after delete: %+v", e)
	}
	if err := s.DeleteStoreEquipment(ctx, a.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("deleted twice: %v", err)
	}
	if _, err := s.AddStoreEquipment(ctx, models.StoreEquipmentInput{StoreID: "00000000-0000-0000-0000-000000000009", ModelID: fridge.ID}); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("unknown store: %v", err)
	}
	if _, err := s.AddStoreEquipment(ctx, models.StoreEquipmentInput{StoreID: store, ModelID: 999999}); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("unknown model: %v", err)
	}

	units, err := s.StoreEquipment(ctx, store)
	if err != nil || len(units) != 3 || units[0].ID != b.ID {
		t.Fatalf("units: %+v %v", units, err)
	}
	if _, err = s.StoreEquipment(ctx, "00000000-0000-0000-0000-000000000009"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown store units: %v", err)
	}

	// A unit changes its model within its type only.
	if err = s.SaveStoreEquipment(ctx, b.ID, models.StoreEquipmentInput{ModelID: fridge.ID, Name: "Шкаф у входа", InvNo: "ОС-2", Place: "Вход"}); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveStoreEquipment(ctx, b.ID, models.StoreEquipmentInput{ModelID: freezer.ID}); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("another type: %v", err)
	}
	if err = s.SaveStoreEquipment(ctx, 999999, models.StoreEquipmentInput{ModelID: fridge.ID}); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown unit: %v", err)
	}
	units, _ = s.StoreEquipment(ctx, store)
	if units[0].ModelID != fridge.ID || units[0].Name != "Шкаф у входа" || units[0].InvNo != "ОС-2" || units[0].Place != "Вход" || units[0].No != 2 {
		t.Fatalf("saved: %+v", units[0])
	}

	// The stores list counts the units by type.
	stores, err := s.EquipmentStores(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]models.EquipmentStore{}
	for _, v := range stores {
		byID[v.ID] = v
	}
	if first := byID[store]; first.Total != 3 || first.Counts[fridge.TypeID] != 2 || first.Counts[freezer.TypeID] != 1 || first.Code != "001" || first.Address != "Адрес" {
		t.Fatalf("store counts: %+v", first)
	}
	if stores[0].ID != store || byID[other].Total != 1 {
		t.Fatalf("stores order or counts: %+v", stores)
	}

	// The plan: the hall, the status and the units on it are saved as a whole; a unit of another store or deleted is passed over.
	if v := byID[store]; v.Hall != nil || v.Layout != models.LayoutDev || v.Placed != 0 || units[0].Plan != nil {
		t.Fatalf("a plan not drawn: %+v %+v", v, units[0])
	}
	layout := func(spots ...models.StoreLayoutUnit) models.EquipmentStore {
		t.Helper()
		if err := s.SaveStoreLayout(ctx, models.StoreLayout{StoreID: store, StoreHall: models.StoreHall{Width: 1000, Depth: 640, Door: 450}, Status: models.LayoutReview, Units: spots}); err != nil {
			t.Fatal(err)
		}
		all, err := s.EquipmentStores(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return all[0]
	}
	spot := models.PlanSpot{X: 0, Y: 120, Rot: 270}
	if v := layout(models.StoreLayoutUnit{ID: b.ID, PlanSpot: spot}, models.StoreLayoutUnit{ID: c.ID, PlanSpot: models.PlanSpot{X: 500}}, models.StoreLayoutUnit{ID: d.ID, PlanSpot: spot}, models.StoreLayoutUnit{ID: a.ID, PlanSpot: spot}); v.Placed != 2 || v.Hall == nil || *v.Hall != (models.StoreHall{Width: 1000, Depth: 640, Door: 450}) || v.Layout != models.LayoutReview || v.Total != 3 {
		t.Fatalf("the plan: %+v", v)
	}
	units, _ = s.StoreEquipment(ctx, store)
	if units[0].Plan == nil || *units[0].Plan != spot {
		t.Fatalf("the place of a unit: %+v", units[0])
	}
	if v := layout(models.StoreLayoutUnit{ID: c.ID, PlanSpot: spot}); v.Placed != 1 {
		t.Fatalf("a unit off the plan: %+v", v)
	}
	if v := layout(); v.Placed != 0 {
		t.Fatalf("an empty plan: %+v", v)
	}
	if err = s.SaveStoreLayout(ctx, models.StoreLayout{StoreID: "00000000-0000-0000-0000-000000000009", StoreHall: models.StoreHall{Width: 1000, Depth: 640, Door: 450}, Status: models.LayoutDev}); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("the plan of an unknown store: %v", err)
	}

	// A model or a type in use and a store with units are not deleted; a model in use does not move to another type.
	if err = s.DeleteEquipmentModel(ctx, fridge2.ID); err != nil {
		t.Fatalf("unused model: %v", err)
	}
	if err = s.DeleteEquipmentType(ctx, typeID["Морозильный шкаф"]); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("type in use: %v", err)
	}
	m := models.EquipmentModelInput{TypeID: fridge.TypeID, Name: "Шкаф в точке"}
	id, err := s.AddEquipmentModel(ctx, m)
	if err != nil {
		t.Fatal(err)
	}
	unit := add(models.StoreEquipmentInput{StoreID: store, ModelID: id})
	m.TypeID = freezer.TypeID
	if err = s.SaveEquipmentModel(ctx, id, m); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("model in use moved: %v", err)
	}
	if err = s.DeleteEquipmentModel(ctx, id); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("model in use deleted: %v", err)
	}
	if err = s.DeleteStore(ctx, uuid.MustParse(store)); err == nil {
		t.Fatal("store with units deleted")
	}
	if err = s.DeleteStoreEquipment(ctx, unit.ID); err != nil {
		t.Fatal(err)
	}
}
