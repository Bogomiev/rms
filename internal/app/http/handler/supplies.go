package handler

import (
	"context"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"

	"rms/internal/domain/models"
	"rms/internal/services"
	"rms/internal/services/supply"
)

// SupplyService is «Хозснабжение»: the central office, the tile of a store, the picking.
type SupplyService interface {
	Setup(context.Context) (models.SupplySetup, error)
	SaveCategory(ctx context.Context, id int64, name, icon string) (int64, error)
	MoveCategory(ctx context.Context, id int64, by int) error
	DeleteCategory(context.Context, int64) error
	SaveItem(context.Context, int64, models.SupplyItemInput) (int64, error)
	PatchItem(context.Context, int64, models.SupplyItemPatch) error
	DeleteItem(context.Context, int64) error
	Photo(context.Context, int64) (models.SupplyPhoto, error)
	SaveGroup(context.Context, int64, models.SupplyGroupInput) (int64, error)
	DeleteGroup(context.Context, int64) error
	RestoreDay(context.Context, int64, string) error
	Schedule(context.Context, string) (models.SupplySchedule, error)
	SaveWindow(context.Context, int64, models.SupplyWindowInput) (int, error)
	DeleteWindow(context.Context, int64) error
	Requests(context.Context, string) (models.SupplyRequests, error)
	Request(context.Context, int64) (models.SupplyRequest, error)
	Print(context.Context, []int64) ([]models.SupplyRequest, error)
	Create(context.Context, models.SupplyRequestInput, int64) (models.SupplyRequest, error)
	SetLine(context.Context, int64, models.SupplyLineInput) (models.SupplyRequest, error)
	Submit(ctx context.Context, id, user int64) (models.SupplyRequest, error)
	Next(ctx context.Context, ids []int64, from int, user int64) error
	Back(ctx context.Context, id, user int64) (models.SupplyRequest, error)
	Return(ctx context.Context, id int64, reason, until string, user int64) (models.SupplyRequest, error)
	Extend(ctx context.Context, id int64, until string, user int64) (models.SupplyRequest, error)
	Delete(context.Context, int64) error
	Store(context.Context, string) (models.SupplyStoreView, error)
	Draft(ctx context.Context, id int64, in models.SupplyDraft, send bool, user int64) (models.SupplyRequest, error)
	Edit(ctx context.Context, id int64, store string, user int64) (models.SupplyRequest, error)
	Accept(ctx context.Context, id int64, in models.SupplyAccept, user int64) (models.SupplyRequest, error)
	Queue(context.Context) (models.SupplyStoreView, error)
	PickerByBadge(context.Context, string) (models.SupplyPickerFound, error)
	Find(context.Context, int64) (models.SupplyFound, error)
	Mark(ctx context.Context, id, item int64, in models.SupplyMark, user int64) (models.SupplyRequest, error)
	Ship(ctx context.Context, id int64, in models.SupplyPicker, user int64) (models.SupplyRequest, error)
	Undo(ctx context.Context, id int64, in models.SupplyPicker, user int64) (models.SupplyRequest, error)
}

func (h *Handler) ConfigureSupplies(s SupplyService) { h.supplies = s }

func supplyResponse(w http.ResponseWriter, r *http.Request, v any, err error) {
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// supplyID is the id in the address of a change; no id — 0, a new record.
func supplyID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	if chi.URLParam(r, "id") == "" {
		return 0, true
	}
	return resourceID(w, r)
}

// supplySaved answers with the id of a record: 201 for a new one.
func supplySaved(w http.ResponseWriter, r *http.Request, was, id int64, err error) {
	if err == nil && was == 0 {
		render.Status(r, http.StatusCreated)
	}
	supplyResponse(w, r, map[string]int64{"id": id}, err)
}

func (h *Handler) SupplySetup(w http.ResponseWriter, r *http.Request) {
	v, e := h.supplies.Setup(r.Context())
	supplyResponse(w, r, v, e)
}

func (h *Handler) SaveSupplyCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := supplyID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name string `json:"name"`
		Icon string `json:"icon"`
	}
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.supplies.SaveCategory(r.Context(), id, in.Name, in.Icon)
	supplySaved(w, r, id, v, e)
}

// MoveSupplyCategory takes {"by": -1 | 1}.
func (h *Handler) MoveSupplyCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in struct {
		By int `json:"by"`
	}
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.supplies.MoveCategory(r.Context(), id, in.By))
}

// supplyDelete removes the record {id} by the method of the service.
func supplyDelete(remove func(context.Context, int64) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := resourceID(w, r)
		if !ok {
			return
		}
		stopperResult(w, r, remove(r.Context(), id))
	}
}
func (h *Handler) DeleteSupplyCategory(w http.ResponseWriter, r *http.Request) {
	supplyDelete(h.supplies.DeleteCategory)(w, r)
}
func (h *Handler) DeleteSupplyItem(w http.ResponseWriter, r *http.Request) {
	supplyDelete(h.supplies.DeleteItem)(w, r)
}
func (h *Handler) DeleteSupplyGroup(w http.ResponseWriter, r *http.Request) {
	supplyDelete(h.supplies.DeleteGroup)(w, r)
}
func (h *Handler) DeleteSupplyWindow(w http.ResponseWriter, r *http.Request) {
	supplyDelete(h.supplies.DeleteWindow)(w, r)
}
func (h *Handler) DeleteSupplyRequest(w http.ResponseWriter, r *http.Request) {
	supplyDelete(h.supplies.Delete)(w, r)
}

func (h *Handler) SaveSupplyItem(w http.ResponseWriter, r *http.Request) {
	id, ok := supplyID(w, r)
	if !ok {
		return
	}
	var in models.SupplyItemInput
	if !decodeRequestLimit(w, r, &in, supply.MaxPhotoBytes*4/3+8192) {
		return
	}
	v, e := h.supplies.SaveItem(r.Context(), id, in)
	supplySaved(w, r, id, v, e)
}

func (h *Handler) PatchSupplyItem(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in models.SupplyItemPatch
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.supplies.PatchItem(r.Context(), id, in))
}

// SupplyPhoto sends the photo of the position {id} (its address changes with the photo: ?v=).
func (h *Handler) SupplyPhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	v, e := h.supplies.Photo(r.Context(), id)
	if e != nil {
		writeServiceError(w, r, e)
		return
	}
	w.Header().Set("Content-Type", v.Type)
	w.Header().Set("Content-Length", strconv.Itoa(len(v.Content)))
	w.Header().Set("Cache-Control", "private, max-age=2592000")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	_, _ = w.Write(v.Content)
}

func (h *Handler) SaveSupplyGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := supplyID(w, r)
	if !ok {
		return
	}
	var in models.SupplyGroupInput
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.supplies.SaveGroup(r.Context(), id, in)
	supplySaved(w, r, id, v, e)
}

// RestoreSupplyDay takes {"day"}: a cancelled day of the weekly schedule comes back.
func (h *Handler) RestoreSupplyDay(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in struct {
		Day string `json:"day"`
	}
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.supplies.RestoreDay(r.Context(), id, in.Day))
}

// SupplySchedule is the windows of four months from ?month=YYYY-MM.
func (h *Handler) SupplySchedule(w http.ResponseWriter, r *http.Request) {
	v, e := h.supplies.Schedule(r.Context(), r.URL.Query().Get("month"))
	supplyResponse(w, r, v, e)
}

// SaveSupplyWindow adds a window with its repeats or changes the window {id}; "left" — the months already set.
func (h *Handler) SaveSupplyWindow(w http.ResponseWriter, r *http.Request) {
	id, ok := supplyID(w, r)
	if !ok {
		return
	}
	var in models.SupplyWindowInput
	if !decodeRequest(w, r, &in) {
		return
	}
	left, e := h.supplies.SaveWindow(r.Context(), id, in)
	if e == nil && id == 0 {
		render.Status(r, http.StatusCreated)
	}
	supplyResponse(w, r, map[string]int{"left": left}, e)
}

// SupplyRequests is the list of the office: ?month=YYYY-MM or all.
func (h *Handler) SupplyRequests(w http.ResponseWriter, r *http.Request) {
	v, e := h.supplies.Requests(r.Context(), r.URL.Query().Get("month"))
	supplyResponse(w, r, v, e)
}

func (h *Handler) SupplyRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	v, e := h.supplies.Request(r.Context(), id)
	supplyResponse(w, r, v, e)
}

// SupplyPrint takes {"ids"} and gives the requests with their lines (a POST: hundreds of numbers do not fit an address).
func (h *Handler) SupplyPrint(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.supplies.Print(r.Context(), in.IDs)
	supplyResponse(w, r, v, e)
}

func (h *Handler) CreateSupplyRequest(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in models.SupplyRequestInput
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.supplies.Create(r.Context(), in, user)
	if e == nil {
		render.Status(r, http.StatusCreated)
	}
	supplyResponse(w, r, v, e)
}

// SupplyNext takes {"ids","from"}: the requests of a status go to the next one together.
func (h *Handler) SupplyNext(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in struct {
		IDs  []int64 `json:"ids"`
		From int     `json:"from"`
	}
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.supplies.Next(r.Context(), in.IDs, in.From, user))
}

func (h *Handler) SetSupplyLine(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in models.SupplyLineInput
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.supplies.SetLine(r.Context(), id, in)
	supplyResponse(w, r, v, e)
}

// supplyStep runs a change of the request {id} without a body.
func (h *Handler) supplyStep(w http.ResponseWriter, r *http.Request, step func(ctx context.Context, id, user int64) (models.SupplyRequest, error)) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	v, e := step(r.Context(), id, user)
	supplyResponse(w, r, v, e)
}
func (h *Handler) SubmitSupplyRequest(w http.ResponseWriter, r *http.Request) {
	h.supplyStep(w, r, h.supplies.Submit)
}
func (h *Handler) BackSupplyRequest(w http.ResponseWriter, r *http.Request) {
	h.supplyStep(w, r, h.supplies.Back)
}

// SupplyPickerByBadge is the picker with the badge scanned on the device of the warehouse.
func (h *Handler) SupplyPickerByBadge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Badge string `json:"badge"`
	}
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.supplies.PickerByBadge(r.Context(), in.Badge)
	supplyResponse(w, r, v, e)
}
func (h *Handler) ShipSupplyRequest(w http.ResponseWriter, r *http.Request) {
	supplyBody(w, r, h.supplies.Ship)
}
func (h *Handler) UndoSupplyRequest(w http.ResponseWriter, r *http.Request) {
	supplyBody(w, r, h.supplies.Undo)
}

// supplyBody runs a change of the request {id} with a body.
func supplyBody[T any](w http.ResponseWriter, r *http.Request, step func(ctx context.Context, id int64, in T, user int64) (models.SupplyRequest, error)) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in T
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := step(r.Context(), id, in, user)
	supplyResponse(w, r, v, e)
}

type supplyUntil struct {
	Reason string `json:"reason"`
	Until  string `json:"until"`
}

// ReturnSupplyRequest takes {"reason","until"}, ExtendSupplyRequest — {"until"}.
func (h *Handler) ReturnSupplyRequest(w http.ResponseWriter, r *http.Request) {
	supplyBody(w, r, func(ctx context.Context, id int64, in supplyUntil, user int64) (models.SupplyRequest, error) {
		return h.supplies.Return(ctx, id, in.Reason, in.Until, user)
	})
}
func (h *Handler) ExtendSupplyRequest(w http.ResponseWriter, r *http.Request) {
	supplyBody(w, r, func(ctx context.Context, id int64, in supplyUntil, user int64) (models.SupplyRequest, error) {
		return h.supplies.Extend(ctx, id, in.Until, user)
	})
}

// SupplyStore is the tile of the store ?store_id=.
func (h *Handler) SupplyStore(w http.ResponseWriter, r *http.Request) {
	v, e := h.supplies.Store(r.Context(), r.URL.Query().Get("store_id"))
	supplyResponse(w, r, v, e)
}

// SupplyDraft keeps the form of the store (send — sends it to the office).
func (h *Handler) SupplyDraft(send bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		supplyBody(w, r, func(ctx context.Context, id int64, in models.SupplyDraft, user int64) (models.SupplyRequest, error) {
			return h.supplies.Draft(ctx, id, in, send, user)
		})
	}
}
func (h *Handler) EditSupplyRequest(w http.ResponseWriter, r *http.Request) {
	supplyBody(w, r, func(ctx context.Context, id int64, in struct {
		StoreID string `json:"store_id"`
	}, user int64) (models.SupplyRequest, error) {
		return h.supplies.Edit(ctx, id, in.StoreID, user)
	})
}
func (h *Handler) AcceptSupplyRequest(w http.ResponseWriter, r *http.Request) {
	supplyBody(w, r, h.supplies.Accept)
}

func (h *Handler) SupplyQueue(w http.ResponseWriter, r *http.Request) {
	v, e := h.supplies.Queue(r.Context())
	supplyResponse(w, r, v, e)
}

// FindSupplyRequest tells the status of the scanned request {id}.
func (h *Handler) FindSupplyRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	v, e := h.supplies.Find(r.Context(), id)
	supplyResponse(w, r, v, e)
}

// MarkSupplyLine is the mark of the picker on the position {item} of the request {id}.
func (h *Handler) MarkSupplyLine(w http.ResponseWriter, r *http.Request) {
	item, err := strconv.ParseInt(chi.URLParam(r, "item"), 10, 64)
	if err != nil || item <= 0 {
		writeServiceError(w, r, services.ErrInvalid)
		return
	}
	supplyBody(w, r, func(ctx context.Context, id int64, in models.SupplyMark, user int64) (models.SupplyRequest, error) {
		return h.supplies.Mark(ctx, id, item, in, user)
	})
}
