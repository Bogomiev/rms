package salesplan

import (
	"context"
	"errors"
	"strings"
	"testing"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type stub struct {
	imported models.SalesPlanImport
	split    models.SalesPlanSplit
	gen      models.SalesPlanGenerate
	edited   models.SalesPlanEdit
	calls    int
	tz       string
}

func (s *stub) SalesPlanYear(_ context.Context, y int, tz string) (models.SalesPlanYear, error) {
	s.calls++
	s.tz = tz
	return models.SalesPlanYear{Year: y}, nil
}
func (s *stub) SalesPlanLog(context.Context, int) ([]models.SalesPlanUpload, error) {
	s.calls++
	return nil, nil
}
func (s *stub) ImportSalesPlan(_ context.Context, in models.SalesPlanImport, _ int64, tz string) (int64, error) {
	s.calls++
	s.imported, s.tz = in, tz
	return 7, nil
}
func (s *stub) EditSalesPlan(_ context.Context, in models.SalesPlanEdit, _ int64, _ string) (*int64, error) {
	s.calls++
	s.edited = in
	return nil, nil
}
func (s *stub) StoreSales(context.Context, string, string) (models.StoreSales, error) {
	s.calls++
	return models.StoreSales{}, nil
}
func (s *stub) SplitSalesPlan(_ context.Context, in models.SalesPlanSplit, _ int64, _ string) error {
	s.calls++
	s.split = in
	return nil
}
func (s *stub) GenerateSalesPlan(_ context.Context, in models.SalesPlanGenerate, _ int64, _ string) (int64, int, error) {
	s.calls++
	s.gen = in
	return 3, 2, nil
}
func (s *stub) SalesMonthData(_ context.Context, tz string) (models.SalesMonthData, error) {
	s.calls++
	return models.SalesMonthData{}, nil
}
func (s *stub) StoreMonitor(_ context.Context, tz string, _ string) (models.StoreMonitor, error) {
	s.calls++
	s.tz = tz
	return models.StoreMonitor{}, nil
}
func (s *stub) SalesWeekdays(_ context.Context, tz string) (models.SalesWeekdays, error) {
	s.calls++
	s.tz = tz
	return models.SalesWeekdays{Weeks: 8}, nil
}
func (s *stub) SalesPlanDays(_ context.Context, y, m int, tz string) (models.SalesPlanDays, error) {
	s.calls++
	s.tz = tz
	return models.SalesPlanDays{Year: y, Month: m}, nil
}

const store = "00000000-0000-0000-0000-000000000001"

func TestImport(t *testing.T) {
	st := &stub{}
	s := New(st, "Europe/Moscow")
	row := models.SalesPlanRow{StoreID: store, Amount: 3_100_000}
	for _, in := range []models.SalesPlanImport{
		{Year: 2026, Month: 0, File: "a.xlsx", Rows: []models.SalesPlanRow{row}},
		{Year: 1999, Month: 3, File: "a.xlsx", Rows: []models.SalesPlanRow{row}},
		{Year: 2026, Month: 3, File: " ", Rows: []models.SalesPlanRow{row}},
		{Year: 2026, Month: 3, File: strings.Repeat("ф", 256), Rows: []models.SalesPlanRow{row}},
		{Year: 2026, Month: 3, File: "a.xlsx"},
		{Year: 2026, Month: 3, File: "a.xlsx", Rows: []models.SalesPlanRow{{StoreID: "bad", Amount: 1}}},
		{Year: 2026, Month: 3, File: "a.xlsx", Rows: []models.SalesPlanRow{{StoreID: store}}},
		{Year: 2026, Month: 3, File: "a.xlsx", Rows: []models.SalesPlanRow{{StoreID: store, Amount: maxAmount + 1}}},
		// Periods that miss a day, overlap, run past the month or have no plan.
		{Year: 2026, Month: 12, File: "a.xlsx", Rows: []models.SalesPlanRow{{StoreID: store, Amount: 9, Periods: []models.SalesPlanPeriod{{From: 1, To: 17, Amount: 3}, {From: 19, To: 31, Amount: 6}}}}},
		{Year: 2026, Month: 12, File: "a.xlsx", Rows: []models.SalesPlanRow{{StoreID: store, Amount: 9, Periods: []models.SalesPlanPeriod{{From: 1, To: 17, Amount: 3}, {From: 17, To: 31, Amount: 6}}}}},
		{Year: 2026, Month: 11, File: "a.xlsx", Rows: []models.SalesPlanRow{{StoreID: store, Amount: 9, Periods: []models.SalesPlanPeriod{{From: 1, To: 17, Amount: 3}, {From: 18, To: 31, Amount: 6}}}}},
		{Year: 2026, Month: 12, File: "a.xlsx", Rows: []models.SalesPlanRow{{StoreID: store, Amount: 9, Periods: []models.SalesPlanPeriod{{From: 1, To: 17, Amount: 3}, {From: 18, To: 30, Amount: 6}}}}},
		{Year: 2026, Month: 12, File: "a.xlsx", Rows: []models.SalesPlanRow{{StoreID: store, Amount: 9, Periods: []models.SalesPlanPeriod{{From: 1, To: 17}, {From: 18, To: 31, Amount: 6}}}}},
		// The same store twice, written differently.
		{Year: 2026, Month: 3, File: "a.xlsx", Rows: []models.SalesPlanRow{row, {StoreID: strings.ToUpper(store), Amount: 5}}},
	} {
		if _, err := s.Import(context.Background(), in, 1); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%+v: %v", in, err)
		}
	}
	if st.calls != 0 {
		t.Fatal("invalid import reached the storage")
	}
	if _, err := s.Import(context.Background(), models.SalesPlanImport{Year: 2026, Month: 3, File: "a.xlsx"}, 0); !errors.Is(err, services.ErrInvalid) {
		t.Fatal("no user")
	}
	id, err := s.Import(context.Background(), models.SalesPlanImport{Year: 2026, Month: 3, File: " План.xlsx ", Rows: []models.SalesPlanRow{row}}, 1)
	if err != nil || id != 7 || st.imported.File != "План.xlsx" || st.tz != "Europe/Moscow" {
		t.Fatalf("import: %d %v %+v", id, err, st.imported)
	}
	periods := []models.SalesPlanPeriod{{From: 1, To: 17, Amount: 2_573_178}, {From: 18, To: 31, Amount: 5_595_640}}
	if _, err = s.Import(context.Background(), models.SalesPlanImport{Year: 2026, Month: 12, File: "План декабрь.xlsx", Rows: []models.SalesPlanRow{{StoreID: store, Amount: 8_168_818, Periods: periods}}}, 1); err != nil || len(st.imported.Rows[0].Periods) != 2 {
		t.Fatalf("import with periods: %v %+v", err, st.imported)
	}
}

func TestEditAndRead(t *testing.T) {
	st := &stub{}
	s := New(st, "UTC")
	amount := func(v int64) *int64 { return &v }
	for _, in := range []models.SalesPlanEdit{
		{Year: 2026, Month: 13, StoreID: store},
		{Year: 2026, Month: 3, StoreID: "x"},
		{Year: 2026, Month: 3, StoreID: store, Amount: amount(0)},
		{Year: 2026, Month: 3, StoreID: store, Amount: amount(-5)},
	} {
		if err := s.Edit(context.Background(), in, 1); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%+v: %v", in, err)
		}
	}
	// nil removes the plan of the store.
	if err := s.Edit(context.Background(), models.SalesPlanEdit{Year: 2026, Month: 3, StoreID: store}, 1); err != nil || st.edited.Amount != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := s.Year(context.Background(), 1900); !errors.Is(err, services.ErrInvalid) {
		t.Fatal("year out of range")
	}
	if _, err := s.Log(context.Background(), 2200); !errors.Is(err, services.ErrInvalid) {
		t.Fatal("log year out of range")
	}
	if _, err := s.StoreSales(context.Background(), "nope"); !errors.Is(err, services.ErrInvalid) {
		t.Fatal("store id")
	}
	if v, err := s.Year(context.Background(), 2026); err != nil || v.Year != 2026 || st.tz != "UTC" {
		t.Fatalf("year: %+v %v", v, err)
	}
	for _, m := range [][2]int{{2026, 0}, {2026, 13}, {1900, 5}} {
		if _, err := s.Days(context.Background(), m[0], m[1]); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("days of %v: %v", m, err)
		}
	}
	if v, err := s.Days(context.Background(), 2026, 12); err != nil || v.Year != 2026 || v.Month != 12 || st.tz != "UTC" {
		t.Fatalf("days: %+v %v", v, err)
	}
}

func (s *stub) StoreDaysSales(_ context.Context, store, _ string) (models.StoreDaysSales, error) {
	return models.StoreDaysSales{StoreID: store}, nil
}

func (s *stub) StoreHoursSales(_ context.Context, store, day string) (models.StoreHoursSales, error) {
	return models.StoreHoursSales{StoreID: store, Date: day}, nil
}
