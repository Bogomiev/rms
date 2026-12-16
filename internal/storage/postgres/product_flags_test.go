package postgres

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"rms/internal/domain/models"
)

// «Не активный»: the goods in the group «НЕИСПОЛЬЗУЕМЫЕ» of 1C at any depth, marked again when the goods or the
// hierarchy change; «Архив»: the name starts with $$$ or has $$$$ in it.
func TestProductFlags(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	id := func(n byte) (v uuid.UUID) { v[15] = n; return }
	unused, child, food := id(1), id(2), id(3)
	groups := []models.ProductHierarchy{
		{ID: unused, Code: inactiveHierarchyCode, Name: "004.НЕИСПОЛЬЗУЕМЫЕ"},
		{ID: child, Code: "00-1", Name: "Старое", ParentID: unused, Level: 1},
		{ID: food, Code: "00-2", Name: "Рыба"},
	}
	items := []models.Product{
		{ID: id(11), Code: "1", Name: "$$$ Икра осетровая", ParentID: child},
		{ID: id(12), Code: "2", Name: "Горбуша $$$$ старая", ParentID: unused},
		{ID: id(13), Code: "3", Name: "Сельдь $$ пряная", ParentID: food},
		{ID: id(14), Code: "4", Name: "  $$$Кета", ParentID: uuid.Nil},
	}
	if err := s.SaveGoods(ctx, models.Goods{Hierarchy: groups, Items: items}); err != nil {
		t.Fatal(err)
	}
	flags := func() map[string][2]bool {
		t.Helper()
		list, err := s.Products(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string][2]bool{}
		for _, p := range list {
			out[p.Code] = [2]bool{p.Inactive, p.Archived}
		}
		return out
	}
	want := map[string][2]bool{"1": {true, true}, "2": {true, true}, "3": {false, false}, "4": {false, true}}
	names, err := s.Products(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range names {
		if p.Code == "1" && p.Name != "Икра осетровая" || p.Code == "4" && p.Name != "Кета" || p.Code == "2" && p.Name != "Горбуша $$$$ старая" {
			t.Fatalf("name without the marks: %q", p.Name)
		}
	}
	if got := flags(); len(got) != 4 || got["1"] != want["1"] || got["2"] != want["2"] || got["3"] != want["3"] || got["4"] != want["4"] {
		t.Fatalf("flags: %v", got)
	}
	// The product moves out of the group (a batch of the goods), the group «Рыба» moves into it (the hierarchy).
	items[0].ParentID, items[0].Name = food, "Икра осетровая"
	if err := s.UpsertProducts(ctx, items[:1]); err != nil {
		t.Fatal(err)
	}
	if got := flags(); got["1"] != [2]bool{false, false} {
		t.Fatalf("moved out: %v", got)
	}
	groups[2].ParentID, groups[2].Level = unused, 1
	if err := s.UpdateProductHierarchy(ctx, groups[2:]); err != nil {
		t.Fatal(err)
	}
	if got := flags(); got["1"] != [2]bool{true, false} || got["3"] != [2]bool{true, false} {
		t.Fatalf("group moved in: %v", got)
	}
}
