package handler

import (
	"context"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"rms/internal/domain/models"
)

// GoodsRequestService is the block «Заявки» of «АРМ товароведа»: the requests of the stores for approval.
type GoodsRequestService interface {
	Requests(context.Context, int) ([]models.Markdown, error)
	Decide(context.Context, int64, bool, models.GoodsRequestDecision, int64) (models.Markdown, error)
	Check(context.Context, int64, int64) (models.Markdown, error)
	Revoke(context.Context, int64, int64) (models.Markdown, error)
	Returns(context.Context, int) ([]models.StoreReturn, error)
	Return(context.Context, string) (models.StoreReturn, error)
	Stores(context.Context, int64) (models.RequestStores, error)
	SetStoreMerchandiser(context.Context, string, *int64) error
	History(context.Context, int64) ([]models.RequestEvent, error)
	Hold(context.Context, int64, int64) (models.Markdown, error)
	Search(context.Context, string) (models.RequestSearch, error)
	SetSettings(context.Context, int64, models.RequestSettings) error
}

// listDays is the period of a list asked by ?days= (RMS keeps it within its bounds; 0 — the default).
func listDays(r *http.Request) int {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	return days
}

// StoreReturns lists the return requests of the stores with the state of their sending to 1C (read only).
func (h *Handler) StoreReturns(w http.ResponseWriter, r *http.Request) {
	v, e := h.goodsRequests.Returns(r.Context(), listDays(r))
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

// StoreReturn gives a return request with its lines and marking codes.
func (h *Handler) StoreReturn(w http.ResponseWriter, r *http.Request) {
	v, e := h.goodsRequests.Return(r.Context(), chi.URLParam(r, "id"))
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

func (h *Handler) ConfigureGoodsRequests(s GoodsRequestService) { h.goodsRequests = s }

// GoodsRequests lists the requests: the active ones and those changed in the last days.
func (h *Handler) GoodsRequests(w http.ResponseWriter, r *http.Request) {
	v, e := h.goodsRequests.Requests(r.Context(), listDays(r))
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

func (h *Handler) ApproveGoodsRequest(w http.ResponseWriter, r *http.Request) {
	h.decideGoodsRequest(w, r, true)
}
func (h *Handler) RejectGoodsRequest(w http.ResponseWriter, r *http.Request) {
	h.decideGoodsRequest(w, r, false)
}

func (h *Handler) decideGoodsRequest(w http.ResponseWriter, r *http.Request, approve bool) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in models.GoodsRequestDecision
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.goodsRequests.Decide(r.Context(), id, approve, in, user)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	render.Status(r, http.StatusOK)
	resourceResponse(w, r, v)
}

// CheckGoodsRequest marks a markdown approved automatically as checked.
func (h *Handler) CheckGoodsRequest(w http.ResponseWriter, r *http.Request) {
	h.changeGoodsRequest(w, r, h.goodsRequests.Check)
}

// RevokeGoodsRequest cancels the approval of a request: it is pending again.
func (h *Handler) RevokeGoodsRequest(w http.ResponseWriter, r *http.Request) {
	h.changeGoodsRequest(w, r, h.goodsRequests.Revoke)
}

// HoldGoodsRequest stops the automatic approval of a pending markdown.
func (h *Handler) HoldGoodsRequest(w http.ResponseWriter, r *http.Request) {
	h.changeGoodsRequest(w, r, h.goodsRequests.Hold)
}

// SearchGoodsRequests finds the requests and the returns by a number (?q=), however old they are.
func (h *Handler) SearchGoodsRequests(w http.ResponseWriter, r *http.Request) {
	v, e := h.goodsRequests.Search(r.Context(), r.URL.Query().Get("q"))
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

// SetGoodsRequestSettings replaces the settings of the user in «Заявки».
func (h *Handler) SetGoodsRequestSettings(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in models.RequestSettings
	if !decodeRequest(w, r, &in) {
		return
	}
	if e := h.goodsRequests.SetSettings(r.Context(), user, in); e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, nil)
}

func (h *Handler) changeGoodsRequest(w http.ResponseWriter, r *http.Request, change func(context.Context, int64, int64) (models.Markdown, error)) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	v, e := change(r.Context(), id, user)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

// GoodsRequestStores gives the stores with their managers, the managers of the department and the user asking.
func (h *Handler) GoodsRequestStores(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	v, e := h.goodsRequests.Stores(r.Context(), user)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

// SetStoreMerchandiser assigns a store to a manager of the department (null — not assigned).
func (h *Handler) SetStoreMerchandiser(w http.ResponseWriter, r *http.Request) {
	var in models.StoreMerchandiser
	if !decodeRequest(w, r, &in) {
		return
	}
	if e := h.goodsRequests.SetStoreMerchandiser(r.Context(), chi.URLParam(r, "store"), in.Merchandiser); e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, nil)
}

// GoodsRequestHistory lists the changes of a request, the oldest first.
func (h *Handler) GoodsRequestHistory(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	v, e := h.goodsRequests.History(r.Context(), id)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}
