package handler

import (
	"context"
	"net/http"

	"github.com/go-chi/render"
	"rms/internal/domain/models"
)

// StoreEquipmentService manages the equipment of the stores; the routes are for admins only.
type StoreEquipmentService interface {
	EquipmentStores(context.Context) ([]models.EquipmentStore, error)
	StoreEquipment(context.Context, string) ([]models.StoreEquipment, error)
	AddStoreEquipment(context.Context, models.StoreEquipmentInput) (models.StoreEquipment, error)
	SaveStoreEquipment(context.Context, int64, models.StoreEquipmentInput) error
	DeleteStoreEquipment(context.Context, int64) error
	SaveStoreLayout(context.Context, models.StoreLayout) error
}

func (h *Handler) ConfigureStoreEquipment(s StoreEquipmentService) { h.storeEquipment = s }

// EquipmentStoreList lists the stores with the number of their units by equipment type.
func (h *Handler) EquipmentStoreList(w http.ResponseWriter, r *http.Request) {
	v, e := h.storeEquipment.EquipmentStores(r.Context())
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

// StoreEquipmentList lists the units of the store given by ?store_id=.
func (h *Handler) StoreEquipmentList(w http.ResponseWriter, r *http.Request) {
	v, e := h.storeEquipment.StoreEquipment(r.Context(), r.URL.Query().Get("store_id"))
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}
func (h *Handler) CreateStoreEquipment(w http.ResponseWriter, r *http.Request) {
	var in models.StoreEquipmentInput
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.storeEquipment.AddStoreEquipment(r.Context(), in)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	render.Status(r, http.StatusCreated)
	resourceResponse(w, r, v)
}
func (h *Handler) SaveStoreEquipment(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in models.StoreEquipmentInput
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.storeEquipment.SaveStoreEquipment(r.Context(), id, in))
}

// SaveStoreLayout saves the plan of the hall of a store with the units on it.
func (h *Handler) SaveStoreLayout(w http.ResponseWriter, r *http.Request) {
	var in models.StoreLayout
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.storeEquipment.SaveStoreLayout(r.Context(), in))
}
func (h *Handler) DeleteStoreEquipment(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	stopperResult(w, r, h.storeEquipment.DeleteStoreEquipment(r.Context(), id))
}
