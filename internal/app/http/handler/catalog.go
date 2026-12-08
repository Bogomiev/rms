package handler

import (
	"github.com/go-chi/render"
	"github.com/google/uuid"
	"net/http"
	"rms/internal/domain/models"
)

func (h *Handler) Products(w http.ResponseWriter, r *http.Request) {
	f, ok := productFilter(w, r)
	if !ok {
		return
	}
	data, err := h.productService.SearchProducts(r.Context(), f)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	for i := range data {
		if data[i].Images == nil {
			data[i].Images = []models.ProductImage{}
		}
	}
	render.JSON(w, r, data)
}

func (h *Handler) ProductHierarchy(w http.ResponseWriter, r *http.Request) {
	f, ok := productFilter(w, r)
	if !ok {
		return
	}
	data, err := h.productService.SearchProductHierarchy(r.Context(), f.ID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	render.JSON(w, r, data)
}

// storeData is a store of the catalog; PriceTypePromo is its promotional price type in 1C (the region of its
// promotions: the stoppers management finds the same promotion in other regions by it).
type storeData struct {
	ID             uuid.UUID `json:"id"`
	UID1C          uuid.UUID `json:"uid_1c"`
	Code           string    `json:"code"`
	Name           string    `json:"name"`
	Address        string    `json:"address"`
	PriceTypePromo uuid.UUID `json:"price_type_promo"`
}
type storesData struct {
	Page       int         `json:"page"`
	PerPage    int         `json:"perPage"`
	TotalPages int         `json:"totalPages"`
	TotalItems int         `json:"totalItems"`
	Items      []storeData `json:"items"`
}

func (h *Handler) Stores(w http.ResponseWriter, r *http.Request) {
	data, err := h.storeService.Stores(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	items := make([]storeData, 0, len(data.Items))
	for _, v := range data.Items {
		items = append(items, storeData{ID: v.ID, UID1C: v.ID, Code: v.Code, Name: v.Name, Address: v.Address, PriceTypePromo: v.PriceTypePromo})
	}
	render.JSON(w, r, storesData{Page: data.Page, PerPage: data.PerPage, TotalPages: data.TotalPages, TotalItems: data.TotalItems, Items: items})
}
func (h *Handler) UserTokenValid(w http.ResponseWriter, r *http.Request) {
	valid, err := h.userService.UserTokenValid(r.Context(), r.URL.Query().Get("token"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if !valid {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	settings, err := h.userService.StoreSelectionSettings(r.Context(), r.URL.Query().Get("token"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	render.JSON(w, r, settings)
}
