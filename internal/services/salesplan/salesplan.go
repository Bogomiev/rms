// Package salesplan keeps the sales plans of the stores by month (uploaded from Excel in the office, admins only)
// and gives a store its sales of today and yesterday against the plan for the dashboard widget.
package salesplan

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/services"
)

const (
	minYear = 2000
	maxYear = 2100
	// maxAmount is a plan of a store for a month, in rubles: 10 billion is far above any store.
	maxAmount   = 10_000_000_000
	maxFileName = 255
	// maxRows allows every store of the network in one file.
	maxRows = 5000
)

type Storage interface {
	SalesPlanYear(context.Context, int, string) (models.SalesPlanYear, error)
	SalesPlanLog(context.Context, int) ([]models.SalesPlanUpload, error)
	ImportSalesPlan(context.Context, models.SalesPlanImport, int64, string) (int64, error)
	EditSalesPlan(context.Context, models.SalesPlanEdit, int64, string) (*int64, error)
	StoreSales(context.Context, string, string) (models.StoreSales, error)
	SalesPlanDays(context.Context, int, int, string) (models.SalesPlanDays, error)
	SplitSalesPlan(context.Context, models.SalesPlanSplit, int64, string) error
	GenerateSalesPlan(context.Context, models.SalesPlanGenerate, int64, string) (int64, int, error)
	SalesWeekdays(context.Context, string) (models.SalesWeekdays, error)
	StoreMonitor(context.Context, string, string) (models.StoreMonitor, error)
	StoreHoursSales(context.Context, string, string) (models.StoreHoursSales, error)
	StoreDaysSales(context.Context, string, string) (models.StoreDaysSales, error)
	SalesMonthData(context.Context, string) (models.SalesMonthData, error)
}

type Service struct {
	storage Storage
	tz      string
	month   *monthCache
}

// New takes the timezone of the scheduler: the upload times and the day of the widget are in it.
func New(s Storage, tz string) *Service { return &Service{storage: s, tz: tz, month: &monthCache{}} }

func validMonth(year, month int) bool {
	return year >= minYear && year <= maxYear && month >= 1 && month <= 12
}
func validAmount(v int64) bool { return v > 0 && v <= maxAmount }
func validStore(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}

func (s *Service) Year(ctx context.Context, year int) (models.SalesPlanYear, error) {
	if year < minYear || year > maxYear {
		return models.SalesPlanYear{}, services.ErrInvalid
	}
	v, err := s.storage.SalesPlanYear(ctx, year, s.tz)
	return v, services.PersonnelError(err)
}

// Days is the stats of a month by day: the plan of each day and the sales of each day of every store.
func (s *Service) Days(ctx context.Context, year, month int) (models.SalesPlanDays, error) {
	if !validMonth(year, month) {
		return models.SalesPlanDays{}, services.ErrInvalid
	}
	v, err := s.storage.SalesPlanDays(ctx, year, month, s.tz)
	return v, services.PersonnelError(err)
}

func (s *Service) Log(ctx context.Context, year int) ([]models.SalesPlanUpload, error) {
	if year < minYear || year > maxYear {
		return nil, services.ErrInvalid
	}
	v, err := s.storage.SalesPlanLog(ctx, year)
	return v, services.PersonnelError(err)
}

// validPeriods tells whether the periods of a row cover the days of the month one after another, each with a
// positive plan (none at all is valid too: the plan of a day is then the plan of the month divided by its days).
func validPeriods(periods []models.SalesPlanPeriod, year, month int) bool {
	days := time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
	next := 1
	for _, p := range periods {
		if p.From != next || p.To < p.From || p.To > days || !validAmount(p.Amount) {
			return false
		}
		next = p.To + 1
	}
	return len(periods) == 0 || next == days+1
}

// Import replaces the plan of a month: at least one row, each store once with a positive plan and periods covering
// the month (or none); an unknown store is not found. A closed month takes the confirmation (otherwise a conflict)
// and keeps its reason; the reason of any other upload is dropped.
func (s *Service) Import(ctx context.Context, in models.SalesPlanImport, user int64) (int64, error) {
	in.File, in.Reason = strings.TrimSpace(in.File), strings.TrimSpace(in.Reason)
	if !in.ConfirmPast {
		in.Reason = ""
	}
	if user <= 0 || !validMonth(in.Year, in.Month) || in.File == "" || utf8.RuneCountInString(in.File) > maxFileName || len(in.Rows) == 0 || len(in.Rows) > maxRows ||
		utf8.RuneCountInString(in.Reason) > maxReason {
		return 0, services.ErrInvalid
	}
	seen := make(map[string]bool, len(in.Rows))
	for i, r := range in.Rows {
		id, err := uuid.Parse(r.StoreID)
		if err != nil || !validAmount(r.Amount) || seen[id.String()] || !validPeriods(r.Periods, in.Year, in.Month) {
			return 0, services.ErrInvalid
		}
		seen[id.String()] = true
		in.Rows[i].StoreID = id.String()
	}
	id, err := s.storage.ImportSalesPlan(ctx, in, user, s.tz)
	return id, services.PersonnelError(err)
}

// Edit corrects the plan of a store for a month that has a plan uploaded; nil removes the plan of the store.
func (s *Service) Edit(ctx context.Context, in models.SalesPlanEdit, user int64) error {
	if user <= 0 || !validMonth(in.Year, in.Month) || !validStore(in.StoreID) || in.Amount != nil && !validAmount(*in.Amount) {
		return services.ErrInvalid
	}
	_, err := s.storage.EditSalesPlan(ctx, in, user, s.tz)
	return services.PersonnelError(err)
}

// StoreMonitor is the monitoring of all the open stores today, yesterday or since the 1st of the month (the office app
// «Мониторинг магазинов»).
func (s *Service) StoreMonitor(ctx context.Context, day string) (models.StoreMonitor, error) {
	if day == "" {
		day = "today"
	}
	if day != "today" && day != "yesterday" && day != "month" {
		return models.StoreMonitor{}, services.ErrInvalid
	}
	v, err := s.storage.StoreMonitor(ctx, s.tz, day)
	return v, services.PersonnelError(err)
}

// StoreHours is the sales of a store by hour today or yesterday (the store card of «АРМ ТУ»).
func (s *Service) StoreHours(ctx context.Context, store, day string) (models.StoreHoursSales, error) {
	if !validStore(store) || day != "" && day != "today" && day != "yesterday" {
		return models.StoreHoursSales{}, services.ErrInvalid
	}
	now := time.Now()
	if loc, err := time.LoadLocation(s.tz); err == nil {
		now = now.In(loc)
	}
	if day == "yesterday" {
		now = now.AddDate(0, 0, -1)
	}
	v, err := s.storage.StoreHoursSales(ctx, store, now.Format(time.DateOnly))
	return v, services.PersonnelError(err)
}

// StoreDays is the plan and the sales of each day of the current month of a store (the store card of «АРМ ТУ»).
func (s *Service) StoreDays(ctx context.Context, store string) (models.StoreDaysSales, error) {
	if !validStore(store) {
		return models.StoreDaysSales{}, services.ErrInvalid
	}
	v, err := s.storage.StoreDaysSales(ctx, store, s.tz)
	return v, services.PersonnelError(err)
}

// StoreSales is the dashboard widget of a store.
func (s *Service) StoreSales(ctx context.Context, store string) (models.StoreSales, error) {
	if !validStore(store) {
		return models.StoreSales{}, services.ErrInvalid
	}
	v, err := s.storage.StoreSales(ctx, store, s.tz)
	if err != nil {
		return v, services.PersonnelError(err)
	}
	data, err := s.monthData(ctx)
	if err != nil {
		return v, err
	}
	v.Month = monthOf(data, store)
	return v, nil
}
