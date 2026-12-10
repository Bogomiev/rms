// Package pricing is «АРМ ценообразователя» in its operational version: the prices of 1C by the pricing models (the
// price types the stores sell by, named by the office) and the stores with their models. RMS does not calculate the
// prices yet: 1C sets them.
package pricing

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/services"
)

type Storage interface {
	PriceModels(context.Context) ([]models.PriceModel, error)
	SavePriceModel(context.Context, uuid.UUID, string, *uuid.UUID) error
	PricingStores(context.Context) ([]models.PricingStore, error)
	PricedProducts(context.Context, []models.PriceModel, string) ([]models.PricedProduct, error)
	PriceHistory(context.Context, []models.PriceModel, uuid.UUID, int) ([]models.PriceRecord, error)
}

// maxName — the name of a model; historyLimit — the records of each price type in the history of a product.
const maxName, historyLimit = 80, 30

type Service struct {
	storage  Storage
	timezone string
}

func New(s Storage, timezone string) *Service { return &Service{storage: s, timezone: timezone} }

func (s *Service) Models(ctx context.Context) ([]models.PriceModel, error) {
	v, e := s.storage.PriceModels(ctx)
	return v, services.PersonnelError(e)
}

// SaveModel names the model of a price type (1–80 characters) and marks its flagship store (empty — none); it answers
// the models as they are now.
func (s *Service) SaveModel(ctx context.Context, priceType string, in models.PriceModelInput) ([]models.PriceModel, error) {
	pt, err := uuid.Parse(priceType)
	name := strings.TrimSpace(in.Name)
	if err != nil || pt == uuid.Nil || name == "" || utf8.RuneCountInString(name) > maxName {
		return nil, services.ErrInvalid
	}
	var flagship *uuid.UUID
	if f := strings.TrimSpace(in.Flagship); f != "" {
		id, err := uuid.Parse(f)
		if err != nil {
			return nil, services.ErrInvalid
		}
		flagship = &id
	}
	if e := s.storage.SavePriceModel(ctx, pt, name, flagship); e != nil {
		return nil, services.PersonnelError(e)
	}
	return s.Models(ctx)
}

func (s *Service) Stores(ctx context.Context) ([]models.PricingStore, error) {
	v, e := s.storage.PricingStores(ctx)
	return v, services.PersonnelError(e)
}

// Prices lists the products with their prices in every model now.
func (s *Service) Prices(ctx context.Context) ([]models.PricedProduct, error) {
	list, e := s.storage.PriceModels(ctx)
	if e != nil {
		return nil, services.PersonnelError(e)
	}
	v, e := s.storage.PricedProducts(ctx, list, s.timezone)
	return v, services.PersonnelError(e)
}

// History lists the latest regular and promotional prices of a product in every model.
func (s *Service) History(ctx context.Context, product string) ([]models.PriceRecord, error) {
	id, err := uuid.Parse(product)
	if err != nil || id == uuid.Nil {
		return nil, services.ErrInvalid
	}
	list, e := s.storage.PriceModels(ctx)
	if e != nil {
		return nil, services.PersonnelError(e)
	}
	v, e := s.storage.PriceHistory(ctx, list, id, historyLimit)
	return v, services.PersonnelError(e)
}
