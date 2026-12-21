package handler

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"

	"rms/internal/domain/models"
	resp "rms/internal/lib/api/response"
	"rms/internal/services/motivation"
)

// MotivationService is «Планы продаж» → «Мотивационные акции» and the widget of the actions on the dashboard of a store.
type MotivationService interface {
	List(context.Context) (models.MotivationList, error)
	Save(context.Context, int64, models.MotivationSave, int64) (models.MotivationAction, error)
	SetResults(context.Context, int64, models.MotivationResults, int64) error
	Delete(context.Context, int64) error
	Products(context.Context, string) ([]models.MotivationProduct, error)
	AddFile(context.Context, models.MotivationFileInput) (models.MotivationFileRef, error)
	File(context.Context, string) (models.MotivationFile, error)
	Store(context.Context, string, string) (models.MotivationCards, error)
}

func (h *Handler) ConfigureMotivation(s MotivationService) { h.motivation = s }

// An action carries the tables of its results: up to a few thousand sellers.
const maxMotivationBytes = 4 << 20

// MotivationList is the section «Мотивационные акции».
func (h *Handler) MotivationList(w http.ResponseWriter, r *http.Request) {
	v, e := h.motivation.List(r.Context())
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

// SaveMotivation adds an action (POST) or replaces the action {id} (PUT); "publish" publishes a draft.
func (h *Handler) SaveMotivation(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var id int64
	if chi.URLParam(r, "id") != "" {
		if id, ok = resourceID(w, r); !ok {
			return
		}
	}
	var in models.MotivationSave
	if !decodeRequestLimit(w, r, &in, maxMotivationBytes) {
		return
	}
	v, e := h.motivation.Save(r.Context(), id, in, user)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	if id == 0 {
		render.Status(r, http.StatusCreated)
	}
	resourceResponse(w, r, v)
}

// SetMotivationResults replaces the results of the action {id}.
func (h *Handler) SetMotivationResults(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in models.MotivationResults
	if !decodeRequestLimit(w, r, &in, maxMotivationBytes) {
		return
	}
	if e := h.motivation.SetResults(r.Context(), id, in, user); e != nil {
		writeServiceError(w, r, e)
		return
	}
	render.JSON(w, r, resp.OK())
}

// DeleteMotivation removes the draft {id}.
func (h *Handler) DeleteMotivation(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	if e := h.motivation.Delete(r.Context(), id); e != nil {
		writeServiceError(w, r, e)
		return
	}
	render.JSON(w, r, resp.OK())
}

// MotivationProducts finds the products by ?q= (code or name).
func (h *Handler) MotivationProducts(w http.ResponseWriter, r *http.Request) {
	v, e := h.motivation.Products(r.Context(), r.URL.Query().Get("q"))
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

// AddMotivationFile keeps an uploaded file ({"name","content" in base64}).
func (h *Handler) AddMotivationFile(w http.ResponseWriter, r *http.Request) {
	var in models.MotivationFileInput
	if !decodeRequestLimit(w, r, &in, motivation.MaxFileBytes*4/3+4096) {
		return
	}
	v, e := h.motivation.AddFile(r.Context(), in)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	render.Status(r, http.StatusCreated)
	resourceResponse(w, r, v)
}

// MotivationFileContent sends a file of an action: a picture, a PDF or an HTML page (in a sandbox, no scripts).
func (h *Handler) MotivationFileContent(w http.ResponseWriter, r *http.Request) {
	f, e := h.motivation.File(r.Context(), chi.URLParam(r, "file"))
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	kind := f.Type
	csp := "default-src 'none'"
	if kind == "text/html" {
		kind = "text/html; charset=utf-8"
		csp = "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:"
	} else if kind == "application/pdf" {
		// The PDF viewer of the browser does not work under a policy.
		csp = ""
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Length", strconv.Itoa(len(f.Content)))
	w.Header().Set("Content-Disposition", "inline; filename*=UTF-8''"+url.PathEscape(f.Name))
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if csp != "" {
		w.Header().Set("Content-Security-Policy", csp)
	}
	_, _ = w.Write(f.Content)
}

// MotivationStore is the widget of the actions of the store ?store_id= today; ?seller= — the current seller.
func (h *Handler) MotivationStore(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v, e := h.motivation.Store(r.Context(), q.Get("store_id"), q.Get("seller"))
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}
