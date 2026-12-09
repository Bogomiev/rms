package handler

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"rms/internal/domain/models"
)

// TerritoryService serves «АРМ ТУ»: the sellers of the stores coming in and out (the site of a store writes them) and
// the favourite stores of the signed-in user.
type TerritoryService interface {
	SellerEvent(context.Context, models.SellerEvent, int64) error
	SellerActivity(context.Context, models.SellerEvent) error
	Favorites(context.Context, int64) (models.FavoriteStores, error)
	SetFavorites(context.Context, int64, models.FavoriteStores) error
}

func (h *Handler) ConfigureTerritory(s TerritoryService) { h.territory = s }

// SellerEvent records a seller of a store coming in or out: {store_id, seller_id, seller_name, kind: in|out}.
func (h *Handler) SellerEvent(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in models.SellerEvent
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.territory.SellerEvent(r.Context(), in, user))
}

// SellerActivity records an action of the seller chosen on a device of a store: {store_id, seller_id, seller_name, at?}.
func (h *Handler) SellerActivity(w http.ResponseWriter, r *http.Request) {
	if _, ok := claimsUser(w, r); !ok {
		return
	}
	var in models.SellerEvent
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.territory.SellerActivity(r.Context(), in))
}

// FavoriteStores is the list of the favourite stores of the user: {stores: [...]}.
func (h *Handler) FavoriteStores(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	v, err := h.territory.Favorites(r.Context(), user)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// SetFavoriteStores replaces the favourite stores of the user: {stores: [...]}.
func (h *Handler) SetFavoriteStores(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in models.FavoriteStores
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.territory.SetFavorites(r.Context(), user, in))
}

// StoreCard is the card of a store for «АРМ ТУ»: {store, owners, regions, users}.
func (h *Handler) StoreCard(w http.ResponseWriter, r *http.Request) {
	v, err := h.storeDirectory.Card(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// PatchStoreCard changes the card of a store from «АРМ ТУ» (the fields given, as the directory; no sale point tag) and
// returns the store changed.
func (h *Handler) PatchStoreCard(w http.ResponseWriter, r *http.Request) {
	var in models.StorePatch
	if !decodeRequest(w, r, &in) {
		return
	}
	v, err := h.storeDirectory.PatchCard(r.Context(), chi.URLParam(r, "id"), in)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}
