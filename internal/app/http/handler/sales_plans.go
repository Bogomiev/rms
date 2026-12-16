package handler

import (
	"context"
	"github.com/go-chi/chi/v5"
	"net/http"
	"strconv"

	"github.com/go-chi/render"
	"rms/internal/domain/models"
)

// SalesPlanService keeps the sales plans of the stores (the /sales_plans routes are for admins only) and gives a
// store its sales against the plan (/sales/store, any signed-in user, like the other store widgets).
type SalesPlanService interface {
	Year(context.Context, int) (models.SalesPlanYear, error)
	Log(context.Context, int) ([]models.SalesPlanUpload, error)
	Import(context.Context, models.SalesPlanImport, int64) (int64, error)
	Edit(context.Context, models.SalesPlanEdit, int64) error
	StoreSales(context.Context, string) (models.StoreSales, error)
	Days(context.Context, int, int) (models.SalesPlanDays, error)
	Split(context.Context, models.SalesPlanSplit, int64) error
	Generate(context.Context, models.SalesPlanGenerate, int64) (int64, int, error)
	Weekdays(context.Context) (models.SalesWeekdays, error)
	StoreMonitor(context.Context, string) (models.StoreMonitor, error)
	StoreHours(context.Context, string, string) (models.StoreHoursSales, error)
	StoreDays(context.Context, string) (models.StoreDaysSales, error)
	Rating(context.Context, string) (models.SalesRating, error)
}

func (h *Handler) ConfigureSalesPlans(s SalesPlanService) { h.salesPlans = s }

// queryYear reads ?year=; a missing or wrong year is a bad request.
func queryYear(w http.ResponseWriter, r *http.Request) (int, bool) {
	year, err := strconv.Atoi(r.URL.Query().Get("year"))
	if err != nil {
		http.Error(w, "year is required", http.StatusBadRequest)
		return 0, false
	}
	return year, true
}

// SalesPlanYear is the table of plans of ?year=.
func (h *Handler) SalesPlanYear(w http.ResponseWriter, r *http.Request) {
	year, ok := queryYear(w, r)
	if !ok {
		return
	}
	v, err := h.salesPlans.Year(r.Context(), year)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// SalesPlanDays is the stats of ?year= and ?month= by day: the plan and the sales of each day of every store.
func (h *Handler) SalesPlanDays(w http.ResponseWriter, r *http.Request) {
	year, ok := queryYear(w, r)
	if !ok {
		return
	}
	month, err := strconv.Atoi(r.URL.Query().Get("month"))
	if err != nil {
		http.Error(w, "month is required", http.StatusBadRequest)
		return
	}
	v, err := h.salesPlans.Days(r.Context(), year, month)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// SplitSalesPlan saves how the plans of stores for a month are spread over its days.
func (h *Handler) SplitSalesPlan(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in models.SalesPlanSplit
	// Every store of the network with a coefficient per day.
	if !decodeRequestLimit(w, r, &in, 4<<20) {
		return
	}
	stopperResult(w, r, h.salesPlans.Split(r.Context(), in, user))
}

// GenerateSalesPlan forms the plan of a month from the plan of another month by a coefficient.
func (h *Handler) GenerateSalesPlan(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in models.SalesPlanGenerate
	if !decodeRequestLimit(w, r, &in, 1<<20) {
		return
	}
	id, n, err := h.salesPlans.Generate(r.Context(), in, user)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	render.Status(r, http.StatusCreated)
	resourceResponse(w, r, map[string]int64{"id": id, "stores": int64(n)})
}

// SalesWeekdays is how the sales of the network spread over the days of the week lately.
func (h *Handler) SalesWeekdays(w http.ResponseWriter, r *http.Request) {
	v, err := h.salesPlans.Weekdays(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// SalesPlanLog is the journal of uploads and edits of ?year=.
func (h *Handler) SalesPlanLog(w http.ResponseWriter, r *http.Request) {
	year, ok := queryYear(w, r)
	if !ok {
		return
	}
	v, err := h.salesPlans.Log(r.Context(), year)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// ImportSalesPlan replaces the plan of a month with the rows read from a file in the browser.
func (h *Handler) ImportSalesPlan(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in models.SalesPlanImport
	// Every store of the network: up to 5000 rows.
	if !decodeRequestLimit(w, r, &in, 1<<20) {
		return
	}
	id, err := h.salesPlans.Import(r.Context(), in, user)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	render.Status(r, http.StatusCreated)
	resourceResponse(w, r, map[string]int64{"id": id})
}

// EditSalesPlan corrects the plan of a store for a month by hand.
func (h *Handler) EditSalesPlan(w http.ResponseWriter, r *http.Request) {
	user, ok := claimsUser(w, r)
	if !ok {
		return
	}
	var in models.SalesPlanEdit
	if !decodeRequest(w, r, &in) {
		return
	}
	stopperResult(w, r, h.salesPlans.Edit(r.Context(), in, user))
}

// StoreMonitor is the monitoring of all the open stores on the day (?day=today, the default, or yesterday): sales
// against the plan, the tasks of the day and the sellers; ?day=month — the sales since the 1st against the plan.
func (h *Handler) StoreMonitor(w http.ResponseWriter, r *http.Request) {
	v, err := h.salesPlans.StoreMonitor(r.Context(), r.URL.Query().Get("day"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// StoreHours is the sales of a store by hour (?day=today, the default, or yesterday) against its usual hours.
func (h *Handler) StoreHours(w http.ResponseWriter, r *http.Request) {
	v, err := h.salesPlans.StoreHours(r.Context(), chi.URLParam(r, "id"), r.URL.Query().Get("day"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// StoreDays is the plan and the sales of a store by day of the current month.
func (h *Handler) StoreDays(w http.ResponseWriter, r *http.Request) {
	v, err := h.salesPlans.StoreDays(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// SalesRating is the rating of the network since the 1st by ?period=today (with today) or past (the days before).
func (h *Handler) SalesRating(w http.ResponseWriter, r *http.Request) {
	v, err := h.salesPlans.Rating(r.Context(), r.URL.Query().Get("period"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// StoreSales is the dashboard widget of the store given by ?store_id=.
func (h *Handler) StoreSales(w http.ResponseWriter, r *http.Request) {
	v, err := h.salesPlans.StoreSales(r.Context(), r.URL.Query().Get("store_id"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}
