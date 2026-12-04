package salesplan

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"rms/internal/domain/models"
	"rms/internal/services"
)

// monthTTL is how long the month of the network is reused: every store asks for its widget every minute, and the
// sales come from 1C every 30 minutes anyway.
const monthTTL = 3 * time.Minute

type monthCache struct {
	mu   sync.Mutex
	at   time.Time
	data models.SalesMonthData
}

// monthData is the month to date of the network, read again when older than monthTTL.
func (s *Service) monthData(ctx context.Context) (models.SalesMonthData, error) {
	s.month.mu.Lock()
	defer s.month.mu.Unlock()
	if !s.month.at.IsZero() && time.Since(s.month.at) < monthTTL {
		return s.month.data, nil
	}
	v, err := s.storage.SalesMonthData(ctx, s.tz)
	if err != nil {
		return v, services.PersonnelError(err)
	}
	s.month.data, s.month.at = v, time.Now()
	return v, nil
}

// The share of the plan done since the 1st: with today — today's plan by the usual pace (no history — none of it);
// past — the days before today; before — the days before yesterday (the place a day ago in «past»). 0, false — no plan
// for the period.
func shareToday(v models.SalesMonthStore) (float64, bool) {
	pace := 0.0
	if v.Pace != nil {
		pace = *v.Pace
	}
	return share(v.SumPast+v.SumToday, v.PlanPast+v.PlanToday*pace)
}
func sharePast(v models.SalesMonthStore) (float64, bool)   { return share(v.SumPast, v.PlanPast) }
func shareBefore(v models.SalesMonthStore) (float64, bool) { return share(v.SumBefore, v.PlanBefore) }
func share(sum, plan float64) (float64, bool) {
	if plan <= 0 {
		return 0, false
	}
	return sum / plan, true
}

// ranking orders the stores with a plan for the period by the share done (more first, then by the name).
func ranking(stores []models.SalesMonthStore, by func(models.SalesMonthStore) (float64, bool)) []models.SalesRatingStore {
	out := []models.SalesRatingStore{}
	for _, v := range stores {
		if !v.HasPlan {
			continue
		}
		if x, ok := by(v); ok {
			out = append(out, models.SalesRatingStore{StoreID: v.StoreID, Name: v.Name, Share: x})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Share != out[j].Share {
			return out[i].Share > out[j].Share
		}
		return out[i].Name < out[j].Name
	})
	for i := range out {
		out[i].Rank = i + 1
	}
	return out
}

// place is the place of the store in the rating now and in the rating a day before (Was; the same when it was not
// there).
func place(store string, now, before []models.SalesRatingStore) *models.SalesPlace {
	at := func(list []models.SalesRatingStore) int {
		for _, v := range list {
			if v.StoreID == store {
				return v.Rank
			}
		}
		return 0
	}
	p := at(now)
	if p == 0 {
		return nil
	}
	was := at(before)
	if was == 0 {
		was = p
	}
	return &models.SalesPlace{Place: p, Was: was, Total: len(now)}
}

// monthOf is the month to date block of the widget of a store (nil: the store is not in the network, closed in 1C).
func monthOf(data models.SalesMonthData, store string) *models.SalesMonth {
	for _, v := range data.Stores {
		if !strings.EqualFold(v.StoreID, store) {
			continue
		}
		out := &models.SalesMonth{Day: data.Day, Days: data.Days, PlanPast: v.PlanPast, SumPast: v.SumPast}
		if !v.HasPlan {
			return out
		}
		plan := v.PlanMonth
		out.Plan = &plan
		past, before := ranking(data.Stores, sharePast), ranking(data.Stores, shareBefore)
		out.Today = place(v.StoreID, ranking(data.Stores, shareToday), past)
		out.Past = place(v.StoreID, past, before)
		return out
	}
	return nil
}

// Rating is the rating of the network since the 1st: with today ("today") or the days before today ("past").
func (s *Service) Rating(ctx context.Context, period string) (models.SalesRating, error) {
	if period != "today" && period != "past" {
		return models.SalesRating{}, services.ErrInvalid
	}
	data, err := s.monthData(ctx)
	if err != nil {
		return models.SalesRating{}, err
	}
	out := models.SalesRating{Period: period, Date: data.Date, Last: data.Day}
	by, sums := shareToday, func(v models.SalesMonthStore) float64 { return v.SumPast + v.SumToday }
	if period == "past" {
		out.Last, by, sums = data.Day-1, sharePast, func(v models.SalesMonthStore) float64 { return v.SumPast }
	}
	out.Stores = ranking(data.Stores, by)
	for i := range out.Stores {
		for _, v := range data.Stores {
			if v.StoreID == out.Stores[i].StoreID {
				out.Stores[i].Sum = sums(v)
			}
		}
	}
	return out, nil
}
