package handler

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"rms/internal/domain/models"
	"rms/internal/services"
)

// FranchiseService tells the owner (franchise) a user manages in «АРМ УФ», the owner of a store and the franchises.
type FranchiseService interface {
	UserOwner(context.Context, int64) (int64, string, error)
	StoreOwner(context.Context, string) (int64, error)
	FranchiseOwners(context.Context) ([]models.FranchiseOwner, error)
}

func (h *Handler) ConfigureFranchise(s FranchiseService) { h.franchise = s }

// franchiseMonitor is the monitoring of «АРМ ТУ» of the stores of the owner of the user; a user given the application
// but no owner (0) sees the stores of every franchise and chooses the owner on the page.
type franchiseMonitor struct {
	models.StoreMonitor
	FranchiseOwnerID int64  `json:"franchise_owner_id"`
	FranchiseOwner   string `json:"franchise_owner"`
}

// franchiseSet is the set of the owners a user sees: the owner given, else every franchise.
func (h *Handler) franchiseSet(w http.ResponseWriter, r *http.Request, owner int64) (map[int64]bool, bool) {
	if owner != 0 {
		return map[int64]bool{owner: true}, true
	}
	list, err := h.franchise.FranchiseOwners(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return nil, false
	}
	set := make(map[int64]bool, len(list))
	for _, o := range list {
		set[o.ID] = true
	}
	return set, true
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

// franchiseStore lets the user see the store of the URL: a store of the owner the user manages, or of any franchise
// for a user without an owner given (not found otherwise).
func (h *Handler) franchiseStore(w http.ResponseWriter, r *http.Request) bool {
	owner, _, ok := h.userOwner(w, r)
	if !ok {
		return false
	}
	set, ok := h.franchiseSet(w, r, owner)
	if !ok {
		return false
	}
	store, err := h.franchise.StoreOwner(r.Context(), chi.URLParam(r, "id"))
	if err == nil && !set[store] {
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
	set, ok := h.franchiseSet(w, r, owner)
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
		if set[s.OwnerID] {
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

// FranchiseStoreDays is the sales of a store of the owner by day, as StoreDays.
func (h *Handler) FranchiseStoreDays(w http.ResponseWriter, r *http.Request) {
	if h.franchiseStore(w, r) {
		h.StoreDays(w, r)
	}
}

// FranchiseStoreCard is the card of a store of the owner, as StoreCard (read only).
func (h *Handler) FranchiseStoreCard(w http.ResponseWriter, r *http.Request) {
	if h.franchiseStore(w, r) {
		h.StoreCard(w, r)
	}
}
