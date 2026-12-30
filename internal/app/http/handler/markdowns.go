package handler

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"rms/internal/domain/models"
	"rms/internal/services/markdown"
	"rms/internal/services/photoreport"
)

// MarkdownService manages markdowns for any signed-in user of the store; positions are approved automatically.
type MarkdownService interface {
	StoreMarkdowns(context.Context, string, string) ([]models.Markdown, error)
	Product(context.Context, string, string) (models.MarkdownProduct, error)
	Add(context.Context, models.MarkdownInput, int64) (models.Markdown, error)
	Finish(context.Context, int64, int64) error
	Withdraw(context.Context, int64, int64) error
	AddPhoto(context.Context, int64, []byte, int64) (string, error)
	Photo(context.Context, string) (string, io.ReadCloser, error)
	Send(context.Context, models.GoodsSend, int64) error
	SetDocument(context.Context, int64, string) error
}

func (h *Handler) ConfigureMarkdowns(s MarkdownService) { h.markdowns = s }

func markdownError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, markdown.ErrPhotosUnavailable) || errors.Is(err, photoreport.ErrPhotosUnavailable) {
		http.Error(w, "photo storage is not configured", http.StatusServiceUnavailable)
		return
	}
	writeServiceError(w, r, err)
}

// StoreMarkdownList lists the requests of the store given by ?store_id= of the kind ?kind= (markdowns by default).
func (h *Handler) StoreMarkdownList(w http.ResponseWriter, r *http.Request) {
	v, e := h.markdowns.StoreMarkdowns(r.Context(), r.URL.Query().Get("store_id"), r.URL.Query().Get("kind"))
	if e != nil {
		markdownError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

// MarkdownProduct finds a product by a scanned barcode: ?store_id=&barcode=.
func (h *Handler) MarkdownProduct(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v, e := h.markdowns.Product(r.Context(), q.Get("store_id"), q.Get("barcode"))
	if e != nil {
		markdownError(w, r, e)
		return
	}
	resourceResponse(w, r, v)
}

func (h *Handler) CreateMarkdown(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in models.MarkdownInput
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.markdowns.Add(r.Context(), in, user)
	if e != nil {
		markdownError(w, r, e)
		return
	}
	render.Status(r, http.StatusCreated)
	resourceResponse(w, r, v)
}

func (h *Handler) FinishMarkdown(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	stopperResult(w, r, h.markdowns.Finish(r.Context(), id, user))
}

// SendMarkdowns: the store sends its approved returns to 1C or writes off its approved write-offs.
func (h *Handler) SendMarkdowns(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in models.GoodsSend
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.markdowns.Send(r.Context(), in, user))
}

// SetMarkdownDocument: the store changes the document of a write-off written off, {"document": "..."}.
func (h *Handler) SetMarkdownDocument(w http.ResponseWriter, r *http.Request) {
	if _, ok := claimsUser(w, r); !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in struct {
		Document string `json:"document"`
	}
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.markdowns.SetDocument(r.Context(), id, in.Document))
}

// WithdrawMarkdown: the store withdraws its request still waiting for approval.
func (h *Handler) WithdrawMarkdown(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	stopperResult(w, r, h.markdowns.Withdraw(r.Context(), id, user))
}

// AddMarkdownPhoto takes {"content": base64} — one photo per request, at most markdown.MaxPhotoBytes.
func (h *Handler) AddMarkdownPhoto(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in struct {
		Content []byte `json:"content"`
	}
	if !decodeRequestLimit(w, r, &in, markdown.MaxPhotoBytes*4/3+1024) {
		return
	}
	photo, e := h.markdowns.AddPhoto(r.Context(), id, in.Content, user)
	if e != nil {
		markdownError(w, r, e)
		return
	}
	render.Status(r, http.StatusCreated)
	resourceResponse(w, r, map[string]string{"id": photo})
}

// MarkdownPhotoContent sends a photo as an image.
func (h *Handler) MarkdownPhotoContent(w http.ResponseWriter, r *http.Request) {
	kind, body, e := h.markdowns.Photo(r.Context(), chi.URLParam(r, "photo"))
	if e != nil {
		markdownError(w, r, e)
		return
	}
	defer body.Close()
	sendPhoto(w, kind, body)
}

func sendPhoto(w http.ResponseWriter, kind string, body io.Reader) {
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	_, _ = io.Copy(w, body)
}
