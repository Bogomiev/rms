package handler

import (
	"context"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"github.com/google/uuid"

	resp "rms/internal/lib/api/response"
	"rms/internal/domain/models"
	"rms/internal/services"
)

// ShelfLifeService is «АРМ товароведа» → «Сроки годности» and the store task «Контроль сроков годности».
type ShelfLifeService interface {
	Setup(context.Context) (models.ShelfLifeSetup, error)
	SetSettings(context.Context, models.ShelfLifeSettings) error
	SaveScheme(context.Context, models.MarkdownScheme) (models.MarkdownScheme, error)
	DeleteScheme(context.Context, int64) error
	SetRule(context.Context, bool, uuid.UUID, models.ShelfLifeRuleInput, int64) error
	SetRules(context.Context, models.ShelfLifeRulesInput, int64) error
	Task(context.Context, int64) (models.ShelfLifeTask, error)
	SetItem(context.Context, int64, uuid.UUID, models.ShelfLifeItemInput, int64) (string, error)
	Tasks(context.Context, int) (models.ShelfLifeTasks, error)
}

func (h *Handler) ConfigureShelfLife(s ShelfLifeService) { h.shelfLife = s }

// ShelfLifeSetup is the section «Настройка сроков годности».
func (h *Handler) ShelfLifeSetup(w http.ResponseWriter, r *http.Request) {
	v, e := h.shelfLife.Setup(r.Context())
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

// SetShelfLifeSettings replaces the classes of the shelf life and the time the store task is due by.
func (h *Handler) SetShelfLifeSettings(w http.ResponseWriter, r *http.Request) {
	var in models.ShelfLifeSettings
	if !decodeRequest(w, r, &in) {
		return
	}
	if e := h.shelfLife.SetSettings(r.Context(), in); e != nil {
		writeServiceError(w, r, e)
		return
	}
	render.JSON(w, r, resp.OK())
}

// SaveMarkdownScheme adds a scheme (POST) or replaces the steps of the scheme {id} (PUT).
func (h *Handler) SaveMarkdownScheme(w http.ResponseWriter, r *http.Request) {
	var in models.MarkdownScheme
	if !decodeRequest(w, r, &in) {
		return
	}
	in.ID = 0
	if chi.URLParam(r, "id") != "" {
		id, ok := resourceID(w, r)
		if !ok {
			return
		}
		in.ID = id
	}
	v, e := h.shelfLife.SaveScheme(r.Context(), in)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

// DeleteMarkdownScheme removes the scheme {id} no rule uses.
func (h *Handler) DeleteMarkdownScheme(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	if e := h.shelfLife.DeleteScheme(r.Context(), id); e != nil {
		writeServiceError(w, r, e)
		return
	}
	render.JSON(w, r, resp.OK())
}

// SetShelfLifeRule replaces the rules of the group {id} of the own hierarchy (/groups/) or of the product {id} (/products/).
func (h *Handler) SetShelfLifeRule(group bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := claimsUser(w, r)
		if !ok {
			return
		}
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			writeServiceError(w, r, services.ErrInvalid)
			return
		}
		var in models.ShelfLifeRuleInput
		if !decodeRequest(w, r, &in) {
			return
		}
		if e := h.shelfLife.SetRule(r.Context(), group, id, in, user); e != nil {
			writeServiceError(w, r, e)
			return
		}
		render.JSON(w, r, resp.OK())
	}
}

// SetShelfLifeRules changes some parts of the rules of many products at once.
func (h *Handler) SetShelfLifeRules(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in models.ShelfLifeRulesInput
	if !decodeRequestLimit(w, r, &in, 1<<20) {
		return
	}
	if e := h.shelfLife.SetRules(r.Context(), in, user); e != nil {
		writeServiceError(w, r, e)
		return
	}
	render.JSON(w, r, resp.OK())
}

// ShelfLifeTasks is the store tasks of today and ?days= before (7 by default) for «Контроль заданий».
func (h *Handler) ShelfLifeTasks(w http.ResponseWriter, r *http.Request) {
	days := 7
	if q := r.URL.Query().Get("days"); q != "" {
		n, err := strconv.Atoi(q)
		if err != nil {
			writeServiceError(w, r, services.ErrInvalid)
			return
		}
		days = n
	}
	v, e := h.shelfLife.Tasks(r.Context(), days)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

// ShelfLifeTask is the store screen of a task «Контроль сроков годности».
func (h *Handler) ShelfLifeTask(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	v, e := h.shelfLife.Task(r.Context(), id)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

// SetShelfLifeItem saves the dates of the position {product} of the task; the author comes from the token.
func (h *Handler) SetShelfLifeItem(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	product, err := uuid.Parse(chi.URLParam(r, "product"))
	if err != nil {
		writeServiceError(w, r, services.ErrInvalid)
		return
	}
	var in models.ShelfLifeItemInput
	if !decodeRequest(w, r, &in) {
		return
	}
	status, e := h.shelfLife.SetItem(r.Context(), id, product, in, user)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, map[string]string{"status": status})
}
