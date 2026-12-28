package handler

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"rms/internal/domain/models"
	"rms/internal/services"
)

// StoreDirectoryService serves the stores directory of the administration.
type StoreDirectoryService interface {
	Directory(context.Context) (models.StoreDirectory, error)
	PatchStores(context.Context, []string, models.StorePatch) ([]models.DirectoryStore, error)
	Testing(context.Context, string) (bool, error)
	Card(context.Context, string) (models.StoreCard, error)
	PatchCard(context.Context, string, models.StorePatch) (models.DirectoryStore, error)
	Owners(context.Context) ([]models.StoreOwner, error)
	SaveOwner(context.Context, models.StoreOwner) (models.StoreOwner, error)
	DeleteOwner(context.Context, int64) error
	Regions(context.Context) ([]models.Region, error)
	SaveRegion(context.Context, models.Region) (models.Region, error)
	DeleteRegion(context.Context, int64) error
}

func (h *Handler) ConfigureStoreDirectory(s StoreDirectoryService) { h.storeDirectory = s }

// StoreTesting tells the site of a store whether it is a testing one.
func (h *Handler) StoreTesting(w http.ResponseWriter, r *http.Request) {
	on, err := h.storeDirectory.Testing(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, map[string]bool{"testing": on})
}

type adminStore struct {
	models.Store
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func toAdminStore(v models.Store) adminStore {
	return adminStore{Store: v, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}

func (h *Handler) AdminStores(w http.ResponseWriter, r *http.Request) {
	stores, err := h.storeService.Stores(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	items := make([]adminStore, 0, len(stores.Items))
	for _, store := range stores.Items {
		items = append(items, toAdminStore(store))
	}
	resourceResponse(w, r, items)
}

// StoreDirectory is the stores directory: {stores, owners, regions, users}.
func (h *Handler) StoreDirectory(w http.ResponseWriter, r *http.Request) {
	v, err := h.storeDirectory.Directory(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// PatchStore changes a store (the fields given; {sale_point_tag} as before) and returns it changed.
func (h *Handler) PatchStore(w http.ResponseWriter, r *http.Request) {
	var in models.StorePatch
	if !decodeRequest(w, r, &in) {
		return
	}
	v, err := h.storeDirectory.PatchStores(r.Context(), []string{chi.URLParam(r, "id")}, in)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if len(v) != 1 {
		writeServiceError(w, r, services.ErrNotFound)
		return
	}
	resourceResponse(w, r, v[0])
}

// PatchStores changes several stores at once: {ids, ...the fields to change}; returns them changed.
func (h *Handler) PatchStores(w http.ResponseWriter, r *http.Request) {
	var in models.StoresPatch
	if !decodeRequest(w, r, &in) {
		return
	}
	v, err := h.storeDirectory.PatchStores(r.Context(), in.IDs, in.StorePatch)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

func (h *Handler) StoreOwners(w http.ResponseWriter, r *http.Request) {
	v, err := h.storeDirectory.Owners(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// SaveStoreOwner adds (POST) or changes (PUT /{id}) an owner: {name, legal_entity, franchise}.
func (h *Handler) SaveStoreOwner(w http.ResponseWriter, r *http.Request) {
	var in models.StoreOwner
	if !decodeRequest(w, r, &in) {
		return
	}
	in.ID = 0
	if id := chi.URLParam(r, "id"); id != "" {
		v, err := strconv.ParseInt(id, 10, 64)
		if err != nil || v <= 0 {
			writeServiceError(w, r, services.ErrInvalid)
			return
		}
		in.ID = v
	}
	v, err := h.storeDirectory.SaveOwner(r.Context(), in)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

func (h *Handler) DeleteStoreOwner(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeServiceError(w, r, services.ErrInvalid)
		return
	}
	stopperResult(w, r, h.storeDirectory.DeleteOwner(r.Context(), id))
}

// Regions is the regions of the stores with the count of their stores.
func (h *Handler) Regions(w http.ResponseWriter, r *http.Request) {
	v, err := h.storeDirectory.Regions(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// SaveRegion adds (POST) or renames (PUT /{id}) a region: {name}.
func (h *Handler) SaveRegion(w http.ResponseWriter, r *http.Request) {
	var in models.Region
	if !decodeRequest(w, r, &in) {
		return
	}
	in.ID = 0
	if id := chi.URLParam(r, "id"); id != "" {
		v, err := strconv.ParseInt(id, 10, 64)
		if err != nil || v <= 0 {
			writeServiceError(w, r, services.ErrInvalid)
			return
		}
		in.ID = v
	}
	v, err := h.storeDirectory.SaveRegion(r.Context(), in)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// DeleteRegion deletes a region no store has (409 otherwise).
func (h *Handler) DeleteRegion(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeServiceError(w, r, services.ErrInvalid)
		return
	}
	stopperResult(w, r, h.storeDirectory.DeleteRegion(r.Context(), id))
}
