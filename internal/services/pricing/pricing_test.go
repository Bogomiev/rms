package pricing

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/services"
)

type fake struct{ saved string }

func (f *fake) PriceModels(context.Context) ([]models.PriceModel, error) { return nil, nil }
func (f *fake) SavePriceModel(_ context.Context, _ uuid.UUID, name string, _ *uuid.UUID) error {
	f.saved = name
	return nil
}
func (f *fake) PricingStores(context.Context) ([]models.PricingStore, error) { return nil, nil }
func (f *fake) PricedProducts(context.Context, []models.PriceModel, string) ([]models.PricedProduct, error) {
	return nil, nil
}
func (f *fake) PriceHistory(context.Context, []models.PriceModel, uuid.UUID, int) ([]models.PriceRecord, error) {
	return nil, nil
}

// A model is named (1–80 characters, trimmed) by a price type; the flagship store is an id or nothing.
func TestSaveModel(t *testing.T) {
	pt := uuid.NewString()
	for _, c := range []struct {
		name, priceType string
		in              models.PriceModelInput
		ok              bool
	}{
		{"named", pt, models.PriceModelInput{Name: " Москва ", Flagship: uuid.NewString()}, true},
		{"no flagship", pt, models.PriceModelInput{Name: "Сочи"}, true},
		{"no name", pt, models.PriceModelInput{Name: " "}, false},
		{"long name", pt, models.PriceModelInput{Name: strings.Repeat("я", 81)}, false},
		{"bad price type", "x", models.PriceModelInput{Name: "Москва"}, false},
		{"nil price type", uuid.Nil.String(), models.PriceModelInput{Name: "Москва"}, false},
		{"bad flagship", pt, models.PriceModelInput{Name: "Москва", Flagship: "1"}, false},
	} {
		f := &fake{}
		_, err := New(f, "UTC").SaveModel(context.Background(), c.priceType, c.in)
		if (err == nil) != c.ok || (!c.ok && !errors.Is(err, services.ErrInvalid)) || (c.ok && f.saved != strings.TrimSpace(c.in.Name)) {
			t.Fatalf("%s: %v %q", c.name, err, f.saved)
		}
	}
	if _, err := New(&fake{}, "UTC").History(context.Background(), "x"); !errors.Is(err, services.ErrInvalid) {
		t.Fatalf("history of a bad product: %v", err)
	}
}
