package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/storage"
)

func TestStorageGroups(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	groups, err := s.StorageGroups(ctx)
	if err != nil || len(groups) != 5 || groups[0].Name != "Икра" || *groups[0].TempMin != -6 || groups[4].TempMin != nil {
		t.Fatalf("seed: %+v %v", groups, err)
	}
	minus, plus := -1.5, 2.0
	id, err := s.AddStorageGroup(ctx, models.StorageGroupInput{Name: "Ларь", Note: "Мороженое", Icon: "snow", TempMin: &minus, TempMax: &plus})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddStorageGroup(ctx, models.StorageGroupInput{Name: "ларь", Icon: "snow"}); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("duplicate name: %v", err)
	}
	if _, err = s.AddStorageGroup(ctx, models.StorageGroupInput{Name: "Полка", Icon: "bag", TempMin: &plus, TempMax: &minus}); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("reversed range: %v", err)
	}

	active, idle, other := uuid.New(), uuid.New(), uuid.New()
	if err = s.UpsertProducts(ctx, []models.Product{{ID: active, Code: "A", Name: "Б товар", IsThermalMode: true}, {ID: idle, Code: "B", Name: "А товар"}, {ID: other, Code: "C", Name: "В товар"}}); err != nil {
		t.Fatal(err)
	}
	if err = s.ReplaceStocks(ctx, []models.Stock{{StoreID: uuid.New(), ProductID: active, Stock: "2"}, {StoreID: uuid.New(), ProductID: idle, Stock: "0"}}); err != nil {
		t.Fatal(err)
	}
	if err = s.SetProductsStorageGroup(ctx, []uuid.UUID{active, idle, active}, &id, false); err != nil {
		t.Fatal(err)
	}
	// An unknown product or group changes nothing.
	missing := int64(32000)
	if err = s.SetProductsStorageGroup(ctx, []uuid.UUID{other, uuid.New()}, &id, false); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("unknown product: %v", err)
	}
	if err = s.SetProductsStorageGroup(ctx, []uuid.UUID{other}, &missing, false); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("unknown group: %v", err)
	}
	products, err := s.StorageGroupProducts(ctx)
	if err != nil || len(products) != 3 || products[0].ID != idle || products[0].Active || *products[0].StorageGroupID != id ||
		!products[1].Active || !products[1].ThermalMode || products[2].StorageGroupID != nil {
		t.Fatalf("products: %+v %v", products, err)
	}
	groups, _ = s.StorageGroups(ctx)
	if g := groups[len(groups)-1]; g.ID != id || g.Products != 2 || g.Active != 1 || *g.TempMin != -1.5 || g.Note != "Мороженое" {
		t.Fatalf("counts: %+v", g)
	}

	if err = s.SetProductsStorageGroup(ctx, []uuid.UUID{idle}, nil, false); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveStorageGroup(ctx, id, models.StorageGroupInput{Name: "Сухой ларь", Icon: "bag"}); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveStorageGroup(ctx, 32000, models.StorageGroupInput{Name: "Нет", Icon: "bag"}); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("missing group: %v", err)
	}
	// Deleting a group leaves its products without a group.
	if err = s.DeleteStorageGroup(ctx, id); err != nil {
		t.Fatal(err)
	}
	products, _ = s.StorageGroupProducts(ctx)
	for _, p := range products {
		if p.StorageGroupID != nil {
			t.Fatalf("after delete: %+v", p)
		}
	}
}
