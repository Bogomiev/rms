package handler

import (
	"context"
	"net/http"

	"github.com/go-chi/render"
	"rms/internal/domain/models"
)

// EquipmentTypeService manages the equipment types of stores; the routes are for admins only, like storage groups.
type EquipmentTypeService interface {
	EquipmentTypes(context.Context) ([]models.EquipmentType, error)
	AddEquipmentType(context.Context, models.EquipmentTypeInput) (models.EquipmentType, error)
	SaveEquipmentType(context.Context, int64, models.EquipmentTypeInput) error
	DeleteEquipmentType(context.Context, int64) error
}

func (h *Handler) ConfigureEquipmentTypes(s EquipmentTypeService) { h.equipmentTypes = s }
func (h *Handler) EquipmentTypeList(w http.ResponseWriter, r *http.Request) {
	v, e := h.equipmentTypes.EquipmentTypes(r.Context())
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}
func (h *Handler) CreateEquipmentType(w http.ResponseWriter, r *http.Request) {
	var in models.EquipmentTypeInput
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.equipmentTypes.AddEquipmentType(r.Context(), in)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	render.Status(r, http.StatusCreated)
	resourceResponse(w, r, v)
}
func (h *Handler) SaveEquipmentType(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in models.EquipmentTypeInput
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.equipmentTypes.SaveEquipmentType(r.Context(), id, in))
}
func (h *Handler) DeleteEquipmentType(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	stopperResult(w, r, h.equipmentTypes.DeleteEquipmentType(r.Context(), id))
}
