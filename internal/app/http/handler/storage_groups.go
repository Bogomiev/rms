package handler

import (
	"context"
	"net/http"

	"github.com/go-chi/render"
	"rms/internal/domain/models"
)

// StorageGroupService manages storage groups and the storage group of products; the routes are for admins only
// (the manager role manages stoppers, not the equipment).
type StorageGroupService interface {
	StorageGroups(context.Context) ([]models.StorageGroup, error)
	AddStorageGroup(context.Context, models.StorageGroupInput) (models.StorageGroup, error)
	SaveStorageGroup(context.Context, int64, models.StorageGroupInput) error
	DeleteStorageGroup(context.Context, int64) error
	Products(context.Context) ([]models.StorageGroupProduct, error)
	SetProductsStorageGroup(context.Context, models.StorageGroupAssignInput) error
	Hierarchy(context.Context) ([]models.StorageHierarchyNode, error)
	SetHierarchyStorageGroup(context.Context, models.StorageHierarchyAssignInput) error
}

func (h *Handler) ConfigureStorageGroups(s StorageGroupService) { h.storageGroups = s }
func (h *Handler) StorageGroupList(w http.ResponseWriter, r *http.Request) {
	v, e := h.storageGroups.StorageGroups(r.Context())
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}
func (h *Handler) CreateStorageGroup(w http.ResponseWriter, r *http.Request) {
	var in models.StorageGroupInput
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.storageGroups.AddStorageGroup(r.Context(), in)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	render.Status(r, http.StatusCreated)
	resourceResponse(w, r, v)
}
func (h *Handler) SaveStorageGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in models.StorageGroupInput
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.storageGroups.SaveStorageGroup(r.Context(), id, in))
}
func (h *Handler) DeleteStorageGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	stopperResult(w, r, h.storageGroups.DeleteStorageGroup(r.Context(), id))
}
func (h *Handler) StorageGroupProducts(w http.ResponseWriter, r *http.Request) {
	v, e := h.storageGroups.Products(r.Context())
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}
func (h *Handler) SetProductsStorageGroup(w http.ResponseWriter, r *http.Request) {
	var in models.StorageGroupAssignInput
	// The whole catalog may be assigned at once: up to 20000 identifiers.
	if !decodeRequestLimit(w, r, &in, 1<<20) {
		return
	}
	stopperResult(w, r, h.storageGroups.SetProductsStorageGroup(r.Context(), in))
}

// StorageHierarchy is the own product hierarchy (loaded in the administration) with the storage group of every node.
func (h *Handler) StorageHierarchy(w http.ResponseWriter, r *http.Request) {
	v, e := h.storageGroups.Hierarchy(r.Context())
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

// SetHierarchyStorageGroup gives nodes of the product hierarchy a storage group ({nodes, storage_group_id}; null — the
// group of the node above).
func (h *Handler) SetHierarchyStorageGroup(w http.ResponseWriter, r *http.Request) {
	var in models.StorageHierarchyAssignInput
	if !decodeRequestLimit(w, r, &in, 1<<20) {
		return
	}
	stopperResult(w, r, h.storageGroups.SetHierarchyStorageGroup(r.Context(), in))
}
