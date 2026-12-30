package handler

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"

	"rms/internal/domain/models"
	"rms/internal/services/photoreport"
)

// PhotoReportService is «Фотоотчёты»: the manager (Day, Report, Check, the settings) and the store (Store, AddShot, … Send).
type PhotoReportService interface {
	Day(ctx context.Context, day string) (models.PhotoDay, error)
	Report(context.Context, int64) (models.PhotoReportView, error)
	Check(ctx context.Context, id int64, in models.PhotoCheck, user int64) (models.PhotoReportView, error)
	Config(context.Context) (models.PhotoConfig, error)
	SaveArea(ctx context.Context, id int64, in models.PhotoAreaInput, user int64) (int64, error)
	DeleteArea(context.Context, int64) error
	SetStores(context.Context, []models.PhotoAreaStore) error
	Store(ctx context.Context, store string) (models.PhotoStoreView, error)
	AddShot(ctx context.Context, id int64, in models.PhotoShotInput, user int64) (models.PhotoReport, error)
	DeleteShot(ctx context.Context, id int64, photo string) (models.PhotoReport, error)
	Skip(ctx context.Context, id int64, object, reason string, user int64) (models.PhotoReport, error)
	Late(ctx context.Context, id int64, in models.PhotoLate, user int64) (models.PhotoReport, error)
	Send(ctx context.Context, id int64, employee string, user int64) (models.PhotoReport, error)
	Photo(ctx context.Context, id string, small bool) (string, io.ReadCloser, error)
}

func (h *Handler) ConfigurePhotoReports(s PhotoReportService) { h.photoReports = s }

// maxPhotoConfigBody holds the areas switched at all the stores at once.
const maxPhotoConfigBody = 1 << 20

// photoResponse answers with v or the error; without the storage of the photos — 503.
func photoResponse(w http.ResponseWriter, r *http.Request, v any, err error) {
	if errors.Is(err, photoreport.ErrPhotosUnavailable) {
		markdownError(w, r, err)
		return
	}
	supplyResponse(w, r, v, err)
}

// photoStep runs a step of the report {id} by the signed-in user with the body in.
func photoStep[T any](w http.ResponseWriter, r *http.Request, limit int64, step func(id, user int64, in T) (any, error)) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in T
	if limit > 0 && !decodeRequestLimit(w, r, &in, limit) || limit == 0 && !decodeRequest(w, r, &in) {
		return
	}
	v, e := step(id, user, in)
	photoResponse(w, r, v, e)
}

// PhotoDay is the reports of the stores on ?day=.
func (h *Handler) PhotoDay(w http.ResponseWriter, r *http.Request) {
	v, e := h.photoReports.Day(r.Context(), r.URL.Query().Get("day"))
	supplyResponse(w, r, v, e)
}

// PhotoReport is the report {id} with the photos before.
func (h *Handler) PhotoReport(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	v, e := h.photoReports.Report(r.Context(), id)
	supplyResponse(w, r, v, e)
}

// CheckPhotoReport accepts the report {id} or asks to take photos again: {accept, remarks}.
func (h *Handler) CheckPhotoReport(w http.ResponseWriter, r *http.Request) {
	photoStep(w, r, maxPhotoConfigBody, func(id, user int64, in models.PhotoCheck) (any, error) {
		return h.photoReports.Check(r.Context(), id, in, user)
	})
}

// PhotoConfig is «Что снимать».
func (h *Handler) PhotoConfig(w http.ResponseWriter, r *http.Request) {
	v, e := h.photoReports.Config(r.Context())
	supplyResponse(w, r, v, e)
}

// AddPhotoArea and SavePhotoArea keep an area of the directory.
func (h *Handler) AddPhotoArea(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in models.PhotoAreaInput
	if !decodeRequestLimit(w, r, &in, maxPhotoConfigBody) {
		return
	}
	id, e := h.photoReports.SaveArea(r.Context(), 0, in, user)
	if e == nil {
		render.Status(r, http.StatusCreated)
	}
	supplyResponse(w, r, map[string]int64{"id": id}, e)
}
func (h *Handler) SavePhotoArea(w http.ResponseWriter, r *http.Request) {
	photoStep(w, r, maxPhotoConfigBody, func(id, user int64, in models.PhotoAreaInput) (any, error) {
		_, e := h.photoReports.SaveArea(r.Context(), id, in, user)
		return map[string]int64{"id": id}, e
	})
}

// DeletePhotoArea deletes the area {id}.
func (h *Handler) DeletePhotoArea(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	stopperResult(w, r, h.photoReports.DeleteArea(r.Context(), id))
}

// SetPhotoStores switches the areas at the stores: {changes}.
func (h *Handler) SetPhotoStores(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Changes []models.PhotoAreaStore `json:"changes"`
	}
	if !decodeRequestLimit(w, r, &in, 2*maxPhotoConfigBody) {
		return
	}
	stopperResult(w, r, h.photoReports.SetStores(r.Context(), in.Changes))
}

// StorePhotoReports is what the store ?store_id= has to shoot.
func (h *Handler) StorePhotoReports(w http.ResponseWriter, r *http.Request) {
	v, e := h.photoReports.Store(r.Context(), r.URL.Query().Get("store_id"))
	supplyResponse(w, r, v, e)
}

// AddPhotoShot takes a photo of the report {id}: {object, frame, note, content: base64}.
func (h *Handler) AddPhotoShot(w http.ResponseWriter, r *http.Request) {
	photoStep(w, r, photoreport.MaxPhotoBytes*4/3+4096, func(id, user int64, in models.PhotoShotInput) (any, error) {
		return h.photoReports.AddShot(r.Context(), id, in, user)
	})
}

// DeletePhotoShot takes the photo {photo} of the report {id} back.
func (h *Handler) DeletePhotoShot(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	v, e := h.photoReports.DeleteShot(r.Context(), id, chi.URLParam(r, "photo"))
	supplyResponse(w, r, v, e)
}

// SkipPhotoObject keeps why an object is not shot: {object, reason}.
func (h *Handler) SkipPhotoObject(w http.ResponseWriter, r *http.Request) {
	type input struct {
		Object string `json:"object"`
		Reason string `json:"reason"`
	}
	photoStep(w, r, 0, func(id, user int64, in input) (any, error) {
		return h.photoReports.Skip(r.Context(), id, in.Object, in.Reason, user)
	})
}

// LatePhotoReport tells that the report will be late: {reason, till}.
func (h *Handler) LatePhotoReport(w http.ResponseWriter, r *http.Request) {
	photoStep(w, r, 0, func(id, user int64, in models.PhotoLate) (any, error) {
		return h.photoReports.Late(r.Context(), id, in, user)
	})
}

// SendPhotoReport hands the report {id} over: {employee}.
func (h *Handler) SendPhotoReport(w http.ResponseWriter, r *http.Request) {
	type input struct {
		Employee string `json:"employee"`
	}
	photoStep(w, r, 0, func(id, user int64, in input) (any, error) {
		return h.photoReports.Send(r.Context(), id, in.Employee, user)
	})
}

// PhotoShotContent sends a photo as an image, ?small=1 — a small one.
func (h *Handler) PhotoShotContent(w http.ResponseWriter, r *http.Request) {
	kind, body, e := h.photoReports.Photo(r.Context(), chi.URLParam(r, "photo"), r.URL.Query().Get("small") == "1")
	if e != nil {
		photoResponse(w, r, nil, e)
		return
	}
	defer body.Close()
	sendPhoto(w, kind, body)
}
