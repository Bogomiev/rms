package postgres

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"rms/internal/domain/models"
)

func TestProductHierarchy(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	ids := make([]uuid.UUID, 7)
	for i := range ids {
		ids[i][15] = byte(i + 1)
	}
	groups := []models.ProductHierarchy{
		{ID: ids[4], ParentID: ids[2], Level: 7},
		{ID: ids[3], ParentID: ids[1], Level: 2},
		{ID: ids[0], Level: 0, Name: "Ягоды"},
		{ID: ids[5], ParentID: ids[3], Level: 3},
		{ID: ids[1], Level: 1, Name: "Овощи"},
		{ID: ids[2], ParentID: ids[0], Level: 2, Name: "Малина"},
		{ID: ids[6], ParentID: ids[0], Level: 2, Name: "Клубника"},
	}
	if err := s.SaveGoods(ctx, models.Goods{Hierarchy: groups}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ProductHierarchy(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var order []uuid.UUID
	var levels []int
	for _, g := range got {
		order = append(order, g.ID)
		levels = append(levels, g.Level)
	}
	if !slices.Equal(order, []uuid.UUID{ids[1], ids[3], ids[5], ids[0], ids[6], ids[2], ids[4]}) ||
		!slices.Equal(levels, []int{1, 2, 3, 0, 2, 2, 7}) {
		t.Fatalf("unexpected tree: %v, levels %v", order, levels)
	}
	got, err = s.ProductHierarchy(ctx, &ids[0])
	if err != nil || len(got) != 2 || got[0].ID != ids[6] || got[1].ID != ids[2] {
		t.Fatalf("unexpected children: %v, %v", got, err)
	}
	got, err = s.SearchProductHierarchy(ctx, &ids[2])
	if err != nil || len(got) != 1 || got[0].ID != ids[2] || got[0].Level != 2 {
		t.Fatalf("unexpected result for group ID: %v, %v", got, err)
	}
	groups[0].Level = 8
	if err := s.SaveGoods(ctx, models.Goods{Hierarchy: groups[:1]}); err != nil {
		t.Fatal(err)
	}
	got, err = s.SearchProductHierarchy(ctx, &ids[4])
	if err != nil || len(got) != 1 || got[0].Level != 8 {
		t.Fatalf("unexpected level after reimport: %v, %v", got, err)
	}
	if err := s.UpdateProductHierarchy(ctx, []models.ProductHierarchy{{ID: ids[0], ParentID: ids[4], Level: 1}}); err == nil {
		t.Fatal("cyclic update succeeded")
	}
	got, err = s.ProductHierarchy(ctx, &uuid.Nil)
	if err != nil || len(got) != 2 || got[0].ID != ids[1] || got[1].ID != ids[0] {
		t.Fatalf("cycle changed roots: %v, %v", got, err)
	}
}

func TestProductCatalogResetPreservesReferences(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	item := models.Product{ID: uuid.New(), Barcodes: []models.BarcodeInfo{{Barcode: "old"}}}
	if _, err := s.AddProduct(ctx, &item); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO product_storage_groups(product_id, storage_group_id)
 SELECT $1, min(id) FROM storage_groups`, item.ID); err != nil {
		t.Fatal(err)
	}
	// CASCADE: the later tables keep only their references to the hierarchy dropped (shelf_life_rules of 050).
	if _, err := s.db.Exec(`DROP TABLE hierarchy_storage_groups;
 DROP TABLE product_hierarchy CASCADE;
 DELETE FROM schema_migrations WHERE version IN ('036_product_hierarchy.sql', '037_product_hierarchy_zero_level.sql', '038_hierarchy_storage_groups.sql')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, s.db); err != nil {
		t.Fatal(err)
	}
	var products, barcodes, links int
	if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM products),
  (SELECT count(*) FROM product_barcodes WHERE product_id = $1),
  (SELECT count(*) FROM product_storage_groups WHERE product_id = $1)`, item.ID).Scan(&products, &barcodes, &links); err != nil {
		t.Fatal(err)
	}
	if products != 0 || barcodes != 1 || links != 1 {
		t.Fatalf("after migration: products=%d barcodes=%d links=%d", products, barcodes, links)
	}
	if _, err := s.db.Exec(`INSERT INTO product_storage_groups(product_id, storage_group_id)
 SELECT $1, min(id) FROM storage_groups`, uuid.New()); err == nil {
		t.Fatal("new missing product reference was accepted")
	}
	item.Marked = true
	item.Barcodes[0].Barcode = "new"
	if err := s.SaveGoods(ctx, models.Goods{Items: []models.Product{item}}); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM product_storage_groups JOIN products ON products.id = product_id WHERE products.id = $1 AND marked`, item.ID).Scan(&links); err != nil || links != 1 {
		t.Fatalf("reference after import: %d, %v", links, err)
	}
}
