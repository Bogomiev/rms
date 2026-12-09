package postgres

import (
	"context"
	"slices"
	"testing"

	"rms/internal/domain/models"
)

// The own product hierarchy: empty before a load; a load replaces the whole hierarchy and keeps its file and time.
func TestProductCategoriesReplace(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	v, err := s.ProductCategories(ctx)
	if err != nil || len(v.Items) != 0 || v.LoadedAt != nil {
		t.Fatalf("empty: %+v %v", v, err)
	}
	first := []models.ProductCategory{{Code: "ЦБ-3", Category: "Икра", Group: "Икра красная", Subgroup: "Икра Кеты"}, {Code: "ЦБ-1", Category: "Бады"}, {Code: "ЦБ-2", Category: "Бады", Group: "Омега"}}
	if err = s.ReplaceProductCategories(ctx, models.ProductCategoriesInput{File: "Каталог (1).xlsx", Items: first}); err != nil {
		t.Fatal(err)
	}
	v, err = s.ProductCategories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	codes := []string{}
	for _, c := range v.Items {
		codes = append(codes, c.Code)
	}
	if !slices.Equal(codes, []string{"ЦБ-1", "ЦБ-2", "ЦБ-3"}) || v.File != "Каталог (1).xlsx" || v.LoadedAt == nil || v.Items[2] != first[0] {
		t.Fatalf("first: %+v", v)
	}
	if err = s.ReplaceProductCategories(ctx, models.ProductCategoriesInput{File: "Каталог (2).xlsx", Items: []models.ProductCategory{{Code: "ЦБ-9", Category: "Напитки", Group: "Вода", Subgroup: "Вода"}}}); err != nil {
		t.Fatal(err)
	}
	if v, err = s.ProductCategories(ctx); err != nil || len(v.Items) != 1 || v.Items[0].Code != "ЦБ-9" || v.File != "Каталог (2).xlsx" {
		t.Fatalf("second: %+v %v", v, err)
	}
}
