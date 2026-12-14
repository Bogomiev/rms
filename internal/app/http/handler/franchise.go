package handler

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"rms/internal/domain/models"
	"rms/internal/services"
)

// FranchiseService tells the owner (franchise) a user manages in «АРМ УФ» and the owner of a store.
type FranchiseService interface {
	UserOwner(context.Context, int64) (int64, string, error)
	StoreOwner(context.Context, string) (int64, error)
}

func (h *Handler) ConfigureFranchise(s FranchiseService) { h.franchise = s }

// franchiseMonitor is the monitoring of «АРМ ТУ» of the stores of the owner of the user (none when no owner is given).
type franchiseMonitor struct {
	models.StoreMonitor
	FranchiseOwnerID int64  `json:"franchise_owner_id"`
	FranchiseOwner   string `json:"franchise_owner"`
}

// userOwner is the owner the signed-in user manages (0 — none given).
func (h *Handler) userOwner(w http.ResponseWriter, r *http.Request) (int64, string, bool) {
	user, ok := claimsUser(w, r)
	if !ok {
		return 0, "", false
	}
	owner, name, err := h.franchise.UserOwner(r.Context(), user)
	if err != nil {
		writeServiceError(w, r, err)
		return 0, "", false
	}
	return owner, name, true
}

// franchiseStore lets the user see the store of the URL: a store of the owner the user manages (not found otherwise).
func (h *Handler) franchiseStore(w http.ResponseWriter, r *http.Request) bool {
	owner, _, ok := h.userOwner(w, r)
	if !ok {
		return false
	}
	store, err := h.franchise.StoreOwner(r.Context(), chi.URLParam(r, "id"))
	if err == nil && (owner == 0 || store != owner) {
		err = services.ErrNotFound
	}
	if err != nil {
		writeServiceError(w, r, err)
		return false
	}
	return true
}

// FranchiseStores is the monitoring (?day= as StoreMonitor) of the stores of the owner the user manages.
func (h *Handler) FranchiseStores(w http.ResponseWriter, r *http.Request) {
	owner, name, ok := h.userOwner(w, r)
	if !ok {
		return
	}
	out := franchiseMonitor{FranchiseOwnerID: owner, FranchiseOwner: name}
	v, err := h.salesPlans.StoreMonitor(r.Context(), r.URL.Query().Get("day"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	out.StoreMonitor = v
	out.Stores = []models.StoreMonitorStore{}
	for _, s := range v.Stores {
		if owner != 0 && s.OwnerID == owner {
			out.Stores = append(out.Stores, s)
		}
	}
	resourceResponse(w, r, out)
}

// FranchiseStoreHours is the sales of a store of the owner by hour, as StoreHours.
func (h *Handler) FranchiseStoreHours(w http.ResponseWriter, r *http.Request) {
	if h.franchiseStore(w, r) {
		h.StoreHours(w, r)
	}
}

// FranchiseStoreCard is the card of a store of the owner, as StoreCard (read only).
func (h *Handler) FranchiseStoreCard(w http.ResponseWriter, r *http.Request) {
	if h.franchiseStore(w, r) {
		h.StoreCard(w, r)
	}
}
