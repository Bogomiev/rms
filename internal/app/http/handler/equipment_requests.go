package handler

import (
	"context"
	"net/http"

	"github.com/go-chi/render"

	"rms/internal/domain/models"
)

// EquipmentRequestService is «Заявки» of the equipment: the office, a store, a technician.
type EquipmentRequestService interface {
	Office(context.Context) (models.EquipmentOffice, error)
	Request(ctx context.Context, id int64) (models.EquipmentRequest, error)
	Assign(ctx context.Context, id int64, in models.EquipmentAssign, user int64) (models.EquipmentRequest, error)
	SaveContractor(context.Context, int64, models.EquipmentContractorInput) (int64, error)
	Store(ctx context.Context, store string) (models.EquipmentStoreRequests, error)
	Mine(ctx context.Context, user int64) (models.EquipmentService, error)
	Card(ctx context.Context, id int64) (models.EquipmentCard, error)
	Scan(ctx context.Context, unit int64) (models.EquipmentCard, error)
	Act(ctx context.Context, id int64, in models.EquipmentAction, user int64) (models.EquipmentCard, error)
}

// ExecutorService is «Исполнители» of the administration.
type ExecutorService interface {
	List(ctx context.Context, from, to string) (models.Executors, error)
	SaveTechnician(ctx context.Context, user int64, in models.TechnicianInput) error
	AddTechnician(context.Context, models.TechnicianInput) (models.ExecutorCreated, error)
	AddPicker(context.Context, models.PickerInput) (models.ExecutorCreated, error)
	SavePicker(ctx context.Context, user int64, in models.PickerInput) error
}

func (h *Handler) ConfigureEquipmentRequests(s EquipmentRequestService, e ExecutorService) {
	h.equipmentRequests, h.executors = s, e
}

// EquipmentRequests is the open requests and the ones closed lately with who may do them.
func (h *Handler) EquipmentRequests(w http.ResponseWriter, r *http.Request) {
	v, e := h.equipmentRequests.Office(r.Context())
	supplyResponse(w, r, v, e)
}

// EquipmentRequest is the request {id} with its history.
func (h *Handler) EquipmentRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	v, e := h.equipmentRequests.Request(r.Context(), id)
	supplyResponse(w, r, v, e)
}

// AssignEquipmentRequest gives the request {id} to a technician or to a contractor.
func (h *Handler) AssignEquipmentRequest(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in models.EquipmentAssign
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.equipmentRequests.Assign(r.Context(), id, in, user)
	supplyResponse(w, r, v, e)
}

// SaveEquipmentContractor adds a contractor or changes the {id}.
func (h *Handler) SaveEquipmentContractor(w http.ResponseWriter, r *http.Request) {
	id, ok := supplyID(w, r)
	if !ok {
		return
	}
	var in models.EquipmentContractorInput
	if !decodeRequestLimit(w, r, &in, 1<<18) {
		return
	}
	v, e := h.equipmentRequests.SaveContractor(r.Context(), id, in)
	supplySaved(w, r, id, v, e)
}

// StoreEquipmentRequests is the requests of the store ?store_id= for the store itself.
func (h *Handler) StoreEquipmentRequests(w http.ResponseWriter, r *http.Request) {
	v, e := h.equipmentRequests.Store(r.Context(), r.URL.Query().Get("store_id"))
	supplyResponse(w, r, v, e)
}

// TechnicianRequests is the page of the technician signed in.
func (h *Handler) TechnicianRequests(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	v, e := h.equipmentRequests.Mine(r.Context(), user)
	supplyResponse(w, r, v, e)
}

// TechnicianCard is the request {id} with its unit; TechnicianUnit — the unit {id} by the code of its label.
func (h *Handler) TechnicianCard(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	v, e := h.equipmentRequests.Card(r.Context(), id)
	supplyResponse(w, r, v, e)
}
func (h *Handler) TechnicianUnit(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	v, e := h.equipmentRequests.Scan(r.Context(), id)
	supplyResponse(w, r, v, e)
}

// ActEquipmentRequest is a step of the technician on the request {id}.
func (h *Handler) ActEquipmentRequest(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in models.EquipmentAction
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.equipmentRequests.Act(r.Context(), id, in, user)
	supplyResponse(w, r, v, e)
}

// Executors is what the sellers, the pickers and the technicians did on the days ?from=&to=.
func (h *Handler) Executors(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v, e := h.executors.List(r.Context(), q.Get("from"), q.Get("to"))
	supplyResponse(w, r, v, e)
}

// executorCreated answers with the new user, its token and PIN.
func executorCreated(w http.ResponseWriter, r *http.Request, v models.ExecutorCreated, err error) {
	if err == nil {
		render.Status(r, http.StatusCreated)
	}
	supplyResponse(w, r, v, err)
}

// AddTechnician makes a technician: {name, phone, region_ids}.
func (h *Handler) AddTechnician(w http.ResponseWriter, r *http.Request) {
	var in models.TechnicianInput
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.executors.AddTechnician(r.Context(), in)
	executorCreated(w, r, v, e)
}

// AddPicker makes a picker of the warehouse: {name, badge}.
func (h *Handler) AddPicker(w http.ResponseWriter, r *http.Request) {
	var in models.PickerInput
	if !decodeRequest(w, r, &in) {
		return
	}
	v, e := h.executors.AddPicker(r.Context(), in)
	executorCreated(w, r, v, e)
}

// SavePicker keeps the name and the badge of the picker {id}.
func (h *Handler) SavePicker(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in models.PickerInput
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.executors.SavePicker(r.Context(), id, in))
}

// SaveTechnician keeps the name, the phone and the regions of the technician {id}.
func (h *Handler) SaveTechnician(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in models.TechnicianInput
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.executors.SaveTechnician(r.Context(), id, in))
}
