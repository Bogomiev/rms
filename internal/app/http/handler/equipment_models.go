package handler

import (
	"context"
	"net/http"

	"github.com/go-chi/render"
	"rms/internal/domain/models"
)

// EquipmentModelService manages the equipment models; the routes are for admins only.
type EquipmentModelService interface {
	EquipmentModels(context.Context) ([]models.EquipmentModel, error)
	AddEquipmentModel(context.Context, models.EquipmentModelInput) (models.EquipmentModel, error)
	SaveEquipmentModel(context.Context, int64, models.EquipmentModelInput) error
	DeleteEquipmentModel(context.Context, int64) error
}

func (h *Handler) ConfigureEquipmentModels(s EquipmentModelService) { h.equipmentModels = s }
func (h *Handler) EquipmentModelList(w http.ResponseWriter, r *http.Request) {
	v, e := h.equipmentModels.EquipmentModels(r.Context())
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}
func (h *Handler) CreateEquipmentModel(w http.ResponseWriter, r *http.Request) {
	var in models.EquipmentModelInput
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.equipmentModels.AddEquipmentModel(r.Context(), in)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	render.Status(r, http.StatusCreated)
	resourceResponse(w, r, v)
}
func (h *Handler) SaveEquipmentModel(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in models.EquipmentModelInput
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.equipmentModels.SaveEquipmentModel(r.Context(), id, in))
}
func (h *Handler) DeleteEquipmentModel(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	stopperResult(w, r, h.equipmentModels.DeleteEquipmentModel(r.Context(), id))
}
