package handler

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"rms/internal/domain/models"
)

// PricingService is «АРМ ценообразователя»: the prices of 1C by the pricing models and the stores.
type PricingService interface {
	Models(context.Context) ([]models.PriceModel, error)
	SaveModel(context.Context, string, models.PriceModelInput) ([]models.PriceModel, error)
	Stores(context.Context) ([]models.PricingStore, error)
	Prices(context.Context) ([]models.PricedProduct, error)
	History(context.Context, string) ([]models.PriceRecord, error)
}

func (h *Handler) ConfigurePricing(s PricingService) { h.pricing = s }

func (h *Handler) PriceModels(w http.ResponseWriter, r *http.Request) {
	v, e := h.pricing.Models(r.Context())
	pricingResponse(w, r, v, e)
}

// SavePriceModel names the model of the price type in the path and marks its flagship store.
func (h *Handler) SavePriceModel(w http.ResponseWriter, r *http.Request) {
	var in models.PriceModelInput
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.pricing.SaveModel(r.Context(), chi.URLParam(r, "price_type"), in)
	pricingResponse(w, r, v, e)
}

func (h *Handler) PricingStores(w http.ResponseWriter, r *http.Request) {
	v, e := h.pricing.Stores(r.Context())
	pricingResponse(w, r, v, e)
}

func (h *Handler) PricingPrices(w http.ResponseWriter, r *http.Request) {
	v, e := h.pricing.Prices(r.Context())
	pricingResponse(w, r, v, e)
}

// PriceHistory lists the latest prices of the product in the path by model.
func (h *Handler) PriceHistory(w http.ResponseWriter, r *http.Request) {
	v, e := h.pricing.History(r.Context(), chi.URLParam(r, "product"))
	pricingResponse(w, r, v, e)
}

func pricingResponse(w http.ResponseWriter, r *http.Request, v any, e error) {
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}
