package salesplan

import (
	"context"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/services"
)

const (
	// maxWeight bounds a coefficient of a day (1 is an average day).
	maxWeight = 100
	// maxK bounds the coefficient of a plan formed from another month.
	maxK = 10
	// maxReason is the length of the reason of an upload for a closed month.
	maxReason = 200
)

var splitMethods = map[string]bool{"even": true, "week": true, "custom": true, "file": true}

func daysIn(year, month int) int { return time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day() }

// validWeights tells whether there are n coefficients, none negative or too large, and their sum is above zero.
func validWeights(w []float64, n int) bool {
	if len(w) != n {
		return false
	}
	var sum float64
	for _, x := range w {
		if math.IsNaN(x) || x < 0 || x > maxWeight {
			return false
		}
		sum += x
	}
	return sum > 0
}

func validK(k float64) bool { return !math.IsNaN(k) && k > 0 && k <= maxK }

// Split saves how the plans of stores for a month are spread over its days: a known method, the coefficients of
// Monday..Sunday for "week" (dropped for the others) and, for each store once, a coefficient per day of the month.
// A closed month is a conflict; a store without a plan for the month is not found.
func (s *Service) Split(ctx context.Context, in models.SalesPlanSplit, user int64) error {
	if user <= 0 || !validMonth(in.Year, in.Month) || !splitMethods[in.Method] || len(in.Stores) == 0 || len(in.Stores) > maxRows {
		return services.ErrInvalid
	}
	if in.Method == "week" {
		if !validWeights(in.Week, 7) {
			return services.ErrInvalid
		}
	} else {
		in.Week = nil
	}
	n := daysIn(in.Year, in.Month)
	seen := make(map[string]bool, len(in.Stores))
	for i, r := range in.Stores {
		id, err := uuid.Parse(r.StoreID)
		if err != nil || seen[id.String()] || !validWeights(r.Weights, n) {
			return services.ErrInvalid
		}
		seen[id.String()] = true
		in.Stores[i].StoreID = id.String()
	}
	return services.PersonnelError(s.storage.SplitSalesPlan(ctx, in, user, s.tz))
}

// Generate forms the plan of a month from the plan of another month by a coefficient (see SalesPlanGenerate); it
// returns the upload and how many stores got a plan. A closed month is a conflict; nothing to form from is not found.
func (s *Service) Generate(ctx context.Context, in models.SalesPlanGenerate, user int64) (int64, int, error) {
	in.File = strings.TrimSpace(in.File)
	if user <= 0 || !validMonth(in.Year, in.Month) || !validMonth(in.BaseYear, in.BaseMonth) || in.Year == in.BaseYear && in.Month == in.BaseMonth ||
		!validK(in.K) || in.File == "" || utf8.RuneCountInString(in.File) > maxFileName || len(in.Stores) > maxRows || len(in.Overrides) > maxRows {
		return 0, 0, services.ErrInvalid
	}
	overrides := make(map[string]float64, len(in.Overrides))
	for store, k := range in.Overrides {
		id, err := uuid.Parse(store)
		if err != nil || !validK(k) {
			return 0, 0, services.ErrInvalid
		}
		overrides[id.String()] = k
	}
	in.Overrides = overrides
	seen := make(map[string]bool, len(in.Stores))
	for i, store := range in.Stores {
		id, err := uuid.Parse(store)
		if err != nil || seen[id.String()] {
			return 0, 0, services.ErrInvalid
		}
		seen[id.String()] = true
		in.Stores[i] = id.String()
	}
	if in.Stores == nil {
		in.Stores = []string{}
	}
	id, n, err := s.storage.GenerateSalesPlan(ctx, in, user, s.tz)
	return id, n, services.PersonnelError(err)
}

// Weekdays is how the sales of the network spread over the days of the week lately (coefficients to the average day).
func (s *Service) Weekdays(ctx context.Context) (models.SalesWeekdays, error) {
	v, err := s.storage.SalesWeekdays(ctx, s.tz)
	return v, services.PersonnelError(err)
}
