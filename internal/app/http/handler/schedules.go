package handler

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"

	"rms/internal/domain/models"
)

// ScheduleService is «Графики и табели» of «АРМ ТУ».
type ScheduleService interface {
	Period(ctx context.Context, from, to string) (models.Schedule, error)
	SetShifts(ctx context.Context, list []models.WorkShift, user int64) error
	AddPerson(context.Context, models.SchedulePersonInput) (int64, error)
	SavePerson(context.Context, int64, models.SchedulePersonInput) error
	SetDay(ctx context.Context, v models.TimesheetDay, user int64) error
	ResetDay(ctx context.Context, executor int64, day string) error
	Export(ctx context.Context, in models.TimesheetExportInput, user int64) error
}

func (h *Handler) ConfigureSchedules(s ScheduleService) { h.schedules = s }

// maxScheduleBody holds the timesheets of the whole network handed over at once.
const maxScheduleBody = 256 << 10

// Schedule is the schedule and the marks of the days ?from=&to=.
func (h *Handler) Schedule(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v, e := h.schedules.Period(r.Context(), q.Get("from"), q.Get("to"))
	supplyResponse(w, r, v, e)
}

// SaveShifts keeps the days changed by hand: {shifts}.
func (h *Handler) SaveShifts(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in struct {
		Shifts []models.WorkShift `json:"shifts"`
	}
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.schedules.SetShifts(r.Context(), in.Shifts, user))
}

// AddSchedulePerson makes a seller of a store with the schedule.
func (h *Handler) AddSchedulePerson(w http.ResponseWriter, r *http.Request) {
	var in models.SchedulePersonInput
	if !decodeRequest(w, r, &in) {
		return
	}
	id, e := h.schedules.AddPerson(r.Context(), in)
	if e == nil {
		render.Status(r, http.StatusCreated)
	}
	supplyResponse(w, r, map[string]int64{"id": id}, e)
}

// SaveSchedulePerson changes the schedule of the seller {id}.
func (h *Handler) SaveSchedulePerson(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in models.SchedulePersonInput
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.schedules.SavePerson(r.Context(), id, in))
}

// SaveTimesheetDay corrects a day of the timesheet.
func (h *Handler) SaveTimesheetDay(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in models.TimesheetDay
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.schedules.SetDay(r.Context(), in, user))
}

// ResetTimesheetDay returns the day {day} of the seller {id} to the marks.
func (h *Handler) ResetTimesheetDay(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	stopperResult(w, r, h.schedules.ResetDay(r.Context(), id, chi.URLParam(r, "day")))
}

// ExportTimesheets marks the timesheets handed over.
func (h *Handler) ExportTimesheets(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in models.TimesheetExportInput
	if !decodeRequestLimit(w, r, &in, maxScheduleBody) {
		return
	}
	stopperResult(w, r, h.schedules.Export(r.Context(), in, user))
}
