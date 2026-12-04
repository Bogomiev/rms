package salesplan

import (
	"context"
	"testing"
	"time"

	"rms/internal/domain/models"
)

func pace(v float64) *float64 { return &v }

// Three stores with plans: the place with today counts today's plan by the usual pace; the place a day ago is the
// place by the days before today; a store without a plan is out of the rating.
func monthFixture() models.SalesMonthData {
	return models.SalesMonthData{Date: "2026-12-10", Day: 10, Days: 31, Stores: []models.SalesMonthStore{
		{StoreID: "a", Name: "01_А", HasPlan: true, PlanMonth: 3_100_000, PlanToday: 100_000, PlanPast: 900_000, PlanBefore: 800_000, SumToday: 30_000, SumPast: 990_000, SumBefore: 800_000, Pace: pace(0.5)},
		{StoreID: "b", Name: "02_Б", HasPlan: true, PlanMonth: 3_100_000, PlanToday: 100_000, PlanPast: 900_000, PlanBefore: 800_000, SumToday: 90_000, SumPast: 950_000, SumBefore: 880_000, Pace: pace(0.5)},
		{StoreID: "c", Name: "03_В", HasPlan: true, PlanMonth: 3_100_000, PlanToday: 100_000, PlanPast: 900_000, PlanBefore: 800_000, SumToday: 0, SumPast: 600_000, SumBefore: 500_000},
		{StoreID: "d", Name: "04_Г", SumPast: 5_000},
	}}
}

func TestMonthPlaces(t *testing.T) {
	data := monthFixture()
	// With today: a 1 020 000 / 950 000, b 1 040 000 / 950 000 — b first; c has no history, today's plan is not counted.
	if r := ranking(data.Stores, shareToday); len(r) != 3 || r[0].StoreID != "b" || r[1].StoreID != "a" || r[2].StoreID != "c" {
		t.Fatalf("today: %+v", r)
	}
	a := monthOf(data, "a")
	if a == nil || a.Plan == nil || *a.Plan != 3_100_000 || a.PlanPast != 900_000 || a.SumPast != 990_000 || a.Day != 10 || a.Days != 31 {
		t.Fatalf("month: %+v", a)
	}
	// a: 2nd with today, 1st by the days before; by the days before 1st, 2nd the day before (b led then).
	if *a.Today != (models.SalesPlace{Place: 2, Was: 1, Total: 3}) || *a.Past != (models.SalesPlace{Place: 1, Was: 2, Total: 3}) {
		t.Fatalf("places: %+v %+v", a.Today, a.Past)
	}
	if d := monthOf(data, "d"); d == nil || d.Plan != nil || d.Today != nil || d.SumPast != 5_000 {
		t.Fatalf("without a plan: %+v", d)
	}
	if monthOf(data, "closed") != nil {
		t.Fatal("a store out of the network")
	}
}

func TestRating(t *testing.T) {
	st := &stub{}
	s := New(st, "UTC")
	s.month.data, s.month.at = monthFixture(), time.Now()
	r, err := s.Rating(context.Background(), "past")
	if err != nil || r.Last != 9 || len(r.Stores) != 3 || r.Stores[0].StoreID != "a" || r.Stores[0].Sum != 990_000 || r.Stores[0].Rank != 1 {
		t.Fatalf("past: %+v %v", r, err)
	}
	if r, err = s.Rating(context.Background(), "today"); err != nil || r.Last != 10 || r.Stores[0].StoreID != "b" || r.Stores[0].Sum != 1_040_000 {
		t.Fatalf("today: %+v %v", r, err)
	}
	if _, err = s.Rating(context.Background(), "week"); err == nil {
		t.Fatal("unknown period")
	}
	// The cached month is used: the storage is not asked.
	if st.calls != 0 {
		t.Fatalf("storage asked %d times", st.calls)
	}
}
