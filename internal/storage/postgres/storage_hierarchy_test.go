package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/storage"
)

// The storage group by the own product hierarchy (loaded in the administration): a node gives its group to the nodes
// and products below it (the nearest node with a group wins); a product set by hand keeps its group or none; a new
// load of the file keeps the groups of the nodes by their names.
func TestStorageGroupsByHierarchy(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	groups, err := s.StorageGroups(ctx)
	if err != nil || len(groups) < 2 {
		t.Fatalf("seed: %+v %v", groups, err)
	}
	caviar, dry := groups[0].ID, groups[len(groups)-1].ID
	file := models.ProductCategoriesInput{File: "Каталог.xlsx", Items: []models.ProductCategory{
		{Code: "P1", Category: "Икра", Group: "Икра красная", Subgroup: "Икра кеты"},
		{Code: "P2", Category: "Икра", Group: "Икра красная"},
		{Code: "P3", Category: "Бакалея"},
		{Code: "P4", Category: "Икра", Group: "Икра красная", Subgroup: "Икра кеты"},
		{Code: "P5", Category: "Икра", Group: "Икра красная", Subgroup: "Икра кеты"},
		{Code: "P7", Category: "Бакалея", Subgroup: "Крупы"},
	}}
	if err = s.ReplaceProductCategories(ctx, file); err != nil {
		t.Fatal(err)
	}
	inLeaf, inChild, inOther, own, none, loose, inSub := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if err = s.UpsertProducts(ctx, []models.Product{
		{ID: inLeaf, Code: "P1", Name: "Кета 1"}, {ID: inChild, Code: "P2", Name: "Кета 2"},
		{ID: inOther, Code: "P3", Name: "Рис"}, {ID: own, Code: "P4", Name: "Кета 3"},
		{ID: none, Code: "P5", Name: "Кета 4"}, {ID: loose, Code: "P6", Name: "Без иерархии"},
		{ID: inSub, Code: "P7", Name: "Гречка"},
	}); err != nil {
		t.Fatal(err)
	}

	// Depth first by name: a subgroup without a product group hangs right under its category.
	nodes, err := s.StorageHierarchy(ctx)
	names := []string{}
	for _, n := range nodes {
		names = append(names, n.Name)
	}
	if err != nil || strings.Join(names, "|") != "Бакалея|Крупы|Икра|Икра красная|Икра кеты" {
		t.Fatalf("tree: %v %v", names, err)
	}
	other, sub, root, child, leaf := nodes[0].ID, nodes[1].ID, nodes[2].ID, nodes[3].ID, nodes[4].ID
	if nodes[0].ParentID != nil || *nodes[1].ParentID != other || nodes[1].Level != 2 || nodes[2].ParentID != nil ||
		*nodes[3].ParentID != root || *nodes[4].ParentID != child || nodes[4].Level != 2 {
		t.Fatalf("tree: %+v", nodes)
	}
	// The root gives caviar to all of it, the leaf gives dry instead; own and none are set by hand.
	if err = s.SetHierarchyStorageGroup(ctx, []uuid.UUID{root}, &caviar); err != nil {
		t.Fatal(err)
	}
	if err = s.SetHierarchyStorageGroup(ctx, []uuid.UUID{leaf}, &dry); err != nil {
		t.Fatal(err)
	}
	if err = s.SetProductsStorageGroup(ctx, []uuid.UUID{own}, &caviar, false); err != nil {
		t.Fatal(err)
	}
	if err = s.SetProductsStorageGroup(ctx, []uuid.UUID{none}, nil, true); err != nil {
		t.Fatal(err)
	}
	missing := int64(32000)
	if err = s.SetHierarchyStorageGroup(ctx, []uuid.UUID{uuid.New()}, &caviar); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("unknown node: %v", err)
	}
	if err = s.SetHierarchyStorageGroup(ctx, []uuid.UUID{other}, &missing); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("unknown group: %v", err)
	}

	products, err := s.StorageGroupProducts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[uuid.UUID]models.StorageGroupProduct{}
	for _, p := range products {
		got[p.ID] = p
	}
	is := func(v *int64, want int64) bool { return v != nil && *v == want }
	if p := got[inLeaf]; !is(p.StorageGroupID, dry) || p.Own || !is(p.HierarchyGroupID, dry) || *p.HierarchyID != leaf {
		t.Fatalf("leaf: %+v", p)
	}
	if p := got[inChild]; !is(p.StorageGroupID, caviar) || p.Own {
		t.Fatalf("child: %+v", p)
	}
	if p := got[inOther]; p.StorageGroupID != nil || p.HierarchyGroupID != nil {
		t.Fatalf("other: %+v", p)
	}
	if p := got[own]; !is(p.StorageGroupID, caviar) || !p.Own || !is(p.HierarchyGroupID, dry) {
		t.Fatalf("own: %+v", p)
	}
	if p := got[none]; p.StorageGroupID != nil || !p.Own || !is(p.HierarchyGroupID, dry) {
		t.Fatalf("none: %+v", p)
	}
	if p := got[loose]; p.StorageGroupID != nil || p.HierarchyID != nil || p.Own {
		t.Fatalf("loose: %+v", p)
	}
	if p := got[inSub]; p.StorageGroupID != nil || *p.HierarchyID != sub {
		t.Fatalf("subgroup: %+v", p)
	}
	groups, _ = s.StorageGroups(ctx)
	count := map[int64]int64{}
	for _, g := range groups {
		count[g.ID] = g.Products
	}
	if count[caviar] != 2 || count[dry] != 1 {
		t.Fatalf("counts: %v", count)
	}

	// The node back to the group above; the product back to the hierarchy; the tree shows the groups of the nodes.
	if err = s.SetHierarchyStorageGroup(ctx, []uuid.UUID{leaf}, nil); err != nil {
		t.Fatal(err)
	}
	if err = s.SetProductsStorageGroup(ctx, []uuid.UUID{none}, nil, false); err != nil {
		t.Fatal(err)
	}
	products, _ = s.StorageGroupProducts(ctx)
	for _, p := range products {
		if (p.ID == inLeaf || p.ID == none) && (!is(p.StorageGroupID, caviar) || p.Own) {
			t.Fatalf("back to the hierarchy: %+v", p)
		}
	}
	nodes, _ = s.StorageHierarchy(ctx)
	if !is(nodes[2].StorageGroupID, caviar) || nodes[4].StorageGroupID != nil {
		t.Fatalf("tree groups: %+v", nodes)
	}

	// A new load of the file keeps the group of the category by its name; a node gone from the file is unknown.
	file.Items = file.Items[:5]
	if err = s.ReplaceProductCategories(ctx, file); err != nil {
		t.Fatal(err)
	}
	if err = s.SetHierarchyStorageGroup(ctx, []uuid.UUID{sub}, &dry); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("gone node: %v", err)
	}
	products, _ = s.StorageGroupProducts(ctx)
	for _, p := range products {
		if p.ID == own && (!is(p.StorageGroupID, caviar) || !is(p.HierarchyGroupID, caviar) || *p.HierarchyID != leaf) {
			t.Fatalf("after the load: %+v", p)
		}
	}
}
