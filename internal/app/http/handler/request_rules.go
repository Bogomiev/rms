package handler

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"

	"rms/internal/domain/models"
)

// RequestRuleService is the reasons of the requests of the stores and the rules of their automatic approval
// («АРМ товароведа» → «Правила и сроки»).
type RequestRuleService interface {
	Setup(context.Context) (models.RequestRules, error)
	SetOn(context.Context, bool) error
	StoreReasons(context.Context, string) (models.StoreReasons, error)
	SaveReason(context.Context, int64, models.RequestReasonInput) error
	DeleteReason(context.Context, int64) error
	SaveRule(context.Context, int64, models.RequestRuleInput, int64) error
	DeleteRule(context.Context, int64) error
	SetDiscounts(context.Context, models.DiscountVariants) error
	Test(context.Context, models.RequestRuleInput) (models.RequestRuleTest, error)
	Verdict(context.Context, int64) (models.RequestVerdict, error)
}

func (h *Handler) ConfigureRequestRules(s RequestRuleService) { h.requestRules = s }

// RequestRules gives the switch, the reasons, the rules and the variants of the discount.
func (h *Handler) RequestRules(w http.ResponseWriter, r *http.Request) {
	h.requestRulesResponse(w, r, nil)
}

// requestRulesResponse answers a change with the whole section as it is now.
func (h *Handler) requestRulesResponse(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	v, e := h.requestRules.Setup(r.Context())
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

// SetRequestRulesMode turns the rules on or off, {"on": true}.
func (h *Handler) SetRequestRulesMode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On bool `json:"on"`
	}
	if !decodeRequest(w, r, &in) {
		return
	}
	h.requestRulesResponse(w, r, h.requestRules.SetOn(r.Context(), in.On))
}

// SetDiscountVariants replaces the variants of the discount of a markdown.
func (h *Handler) SetDiscountVariants(w http.ResponseWriter, r *http.Request) {
	var in models.DiscountVariants
	if !decodeRequest(w, r, &in) {
		return
	}
	h.requestRulesResponse(w, r, h.requestRules.SetDiscounts(r.Context(), in))
}

// pathID is the id of the path, 0 for a new record.
func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	if chi.URLParam(r, "id") == "" {
		return 0, true
	}
	return resourceID(w, r)
}

// SaveRequestReason adds a reason (POST) or changes the reason {id} (PUT).
func (h *Handler) SaveRequestReason(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in models.RequestReasonInput
	if !decodeRequest(w, r, &in) {
		return
	}
	h.requestRulesResponse(w, r, h.requestRules.SaveReason(r.Context(), id, in))
}

// DeleteRequestReason removes the reason {id} no request and no rule has.
func (h *Handler) DeleteRequestReason(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	h.requestRulesResponse(w, r, h.requestRules.DeleteReason(r.Context(), id))
}

// SaveRequestRule adds a rule (POST) or replaces the rule {id} (PUT).
func (h *Handler) SaveRequestRule(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in models.RequestRuleInput
	if !decodeRequest(w, r, &in) {
		return
	}
	h.requestRulesResponse(w, r, h.requestRules.SaveRule(r.Context(), id, in, user))
}

// DeleteRequestRule removes the rule {id} never used, not the default one and not chosen anywhere.
func (h *Handler) DeleteRequestRule(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	h.requestRulesResponse(w, r, h.requestRules.DeleteRule(r.Context(), id))
}

// TestRequestRule counts the requests waiting for approval that meet the rule being edited; nothing is changed.
func (h *Handler) TestRequestRule(w http.ResponseWriter, r *http.Request) {
	var in models.RequestRuleInput
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.requestRules.Test(r.Context(), in)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	render.Status(r, http.StatusOK)
	resourceResponse(w, r, v)
}

// GoodsRequestRule tells how the rules look at the pending request {id}.
func (h *Handler) GoodsRequestRule(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	v, e := h.requestRules.Verdict(r.Context(), id)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

// StoreRequestReasons is the reasons a store chooses from for a request of the kind ?kind= (a markdown by default).
func (h *Handler) StoreRequestReasons(w http.ResponseWriter, r *http.Request) {
	v, e := h.requestRules.StoreReasons(r.Context(), r.URL.Query().Get("kind"))
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}
