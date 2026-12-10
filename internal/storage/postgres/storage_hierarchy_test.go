package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/storage"
)

// The storage group by the product hierarchy: a node gives its group to the nodes and products below it (the nearest
// node with a group wins); a product set by hand keeps its group or none.
func TestStorageGroupsByHierarchy(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	groups, err := s.StorageGroups(ctx)
	if err != nil || len(groups) < 2 {
		t.Fatalf("seed: %+v %v", groups, err)
	}
	caviar, dry := groups[0].ID, groups[len(groups)-1].ID
	root, child, leaf, other := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if err = s.SaveGoods(ctx, models.Goods{Hierarchy: []models.ProductHierarchy{
		{ID: root, Code: "1", Name: "Икра", Level: 0},
		{ID: child, Code: "2", Name: "Икра красная", ParentID: root, Level: 1},
		{ID: leaf, Code: "3", Name: "Икра кеты", ParentID: child, Level: 2},
		{ID: other, Code: "4", Name: "Бакалея", Level: 0},
	}}); err != nil {
		t.Fatal(err)
	}
	inLeaf, inChild, inOther, own, none, loose := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if err = s.UpsertProducts(ctx, []models.Product{
		{ID: inLeaf, Code: "P1", Name: "Кета 1", ParentID: leaf}, {ID: inChild, Code: "P2", Name: "Кета 2", ParentID: child},
		{ID: inOther, Code: "P3", Name: "Рис", ParentID: other}, {ID: own, Code: "P4", Name: "Кета 3", ParentID: leaf},
		{ID: none, Code: "P5", Name: "Кета 4", ParentID: leaf}, {ID: loose, Code: "P6", Name: "Без иерархии"},
	}); err != nil {
		t.Fatal(err)
	}

	nodes, err := s.StorageHierarchy(ctx)
	if err != nil || len(nodes) != 4 || nodes[0].ID != other || nodes[1].ID != root || nodes[2].ID != child || nodes[3].ID != leaf ||
		nodes[1].ParentID != nil || *nodes[2].ParentID != root || nodes[3].Level != 2 {
		t.Fatalf("tree: %+v %v", nodes, err)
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
	if !is(nodes[1].StorageGroupID, caviar) || nodes[3].StorageGroupID != nil {
		t.Fatalf("tree groups: %+v", nodes)
	}
}
