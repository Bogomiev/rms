package productcategory

import (
	"context"
	"errors"
	"strings"
	"testing"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type fakeStorage struct {
	saved *models.ProductCategoriesInput
}

func (f *fakeStorage) ProductCategories(context.Context) (models.ProductCategories, error) {
	if f.saved == nil {
		return models.ProductCategories{Items: []models.ProductCategory{}}, nil
	}
	return models.ProductCategories{Items: f.saved.Items, File: f.saved.File}, nil
}
func (f *fakeStorage) ReplaceProductCategories(_ context.Context, in models.ProductCategoriesInput) error {
	f.saved = &in
	return nil
}

func TestReplaceValidates(t *testing.T) {
	ok := func() []models.ProductCategory {
		return []models.ProductCategory{{Code: " ЦБ-1 ", Category: " Икра ", Group: "Икра красная", Subgroup: ""}, {Code: "ЦБ-2", Category: "Бады"}}
	}
	long := strings.Repeat("я", 101)
	for name, items := range map[string][]models.ProductCategory{
		"empty":         {},
		"no code":       {{Code: " ", Category: "Бады"}},
		"no category":   {{Code: "ЦБ-1", Category: " "}},
		"twice":         {{Code: "ЦБ-1", Category: "Бады"}, {Code: " ЦБ-1", Category: "Икра"}},
		"long group":    {{Code: "ЦБ-1", Category: "Бады", Group: long}},
		"long subgroup": {{Code: "ЦБ-1", Category: "Бады", Subgroup: long}},
	} {
		f := &fakeStorage{}
		if _, err := New(f).Replace(context.Background(), models.ProductCategoriesInput{Items: items}); !errors.Is(err, services.ErrInvalid) || f.saved != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	f := &fakeStorage{}
	got, err := New(f).Replace(context.Background(), models.ProductCategoriesInput{File: " Каталог.xlsx ", Items: ok()})
	if err != nil {
		t.Fatal(err)
	}
	if got.File != "Каталог.xlsx" || len(got.Items) != 2 || got.Items[0].Code != "ЦБ-1" || got.Items[0].Category != "Икра" {
		t.Fatalf("saved: %+v", got)
	}
}
