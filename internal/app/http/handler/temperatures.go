package handler

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"

	"rms/internal/domain/models"
)

// TemperatureService is «Журналы температур»: the office (Day, Sheet, Log) and the store (Store, Save).
type TemperatureService interface {
	Day(ctx context.Context, day string) (models.TemperatureDay, error)
	Sheet(ctx context.Context, store, day string) (models.TemperatureSheet, error)
	Log(ctx context.Context, unit int64) (models.TemperatureLog, error)
	Store(ctx context.Context, store string) (models.TemperatureStoreView, error)
	Save(ctx context.Context, in models.TemperatureInput, user int64) (models.TemperatureStoreView, error)
}

func (h *Handler) ConfigureTemperatures(s TemperatureService) { h.temperatures = s }

// TemperatureDay is the journals of the stores on ?day= (today by default).
func (h *Handler) TemperatureDay(w http.ResponseWriter, r *http.Request) {
	v, e := h.temperatures.Day(r.Context(), r.URL.Query().Get("day"))
	supplyResponse(w, r, v, e)
}

// TemperatureSheet is the journal of the store {store} on ?day=.
func (h *Handler) TemperatureSheet(w http.ResponseWriter, r *http.Request) {
	v, e := h.temperatures.Sheet(r.Context(), chi.URLParam(r, "store"), r.URL.Query().Get("day"))
	supplyResponse(w, r, v, e)
}

// TemperatureLog is the readings of the unit {id} for two weeks.
func (h *Handler) TemperatureLog(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	v, e := h.temperatures.Log(r.Context(), id)
	supplyResponse(w, r, v, e)
}

// TemperatureStore is the journal of today of the store ?store_id= for the store itself.
func (h *Handler) TemperatureStore(w http.ResponseWriter, r *http.Request) {
	v, e := h.temperatures.Store(r.Context(), r.URL.Query().Get("store_id"))
	supplyResponse(w, r, v, e)
}

// SaveTemperatures takes a check of a store and answers with its journal.
func (h *Handler) SaveTemperatures(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in models.TemperatureInput
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.temperatures.Save(r.Context(), in, user)
	if e == nil {
		render.Status(r, http.StatusCreated)
	}
	supplyResponse(w, r, v, e)
}
