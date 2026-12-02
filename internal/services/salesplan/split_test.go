package salesplan

import (
	"context"
	"errors"
	"strings"
	"testing"

	"rms/internal/domain/models"
	"rms/internal/services"
)

func TestImportReason(t *testing.T) {
	st := &stub{}
	s := New(st, "UTC")
	in := models.SalesPlanImport{Year: 2026, Month: 5, File: "a.xlsx", Rows: []models.SalesPlanRow{{StoreID: store, Amount: 1000}}, Reason: "  причина  "}
	if _, err := s.Import(context.Background(), in, 1); err != nil || st.imported.Reason != "" {
		t.Fatalf("a reason without the confirmation is dropped: %v %q", err, st.imported.Reason)
	}
	in.ConfirmPast = true
	if _, err := s.Import(context.Background(), in, 1); err != nil || st.imported.Reason != "причина" || !st.imported.ConfirmPast {
		t.Fatalf("reason: %v %+v", err, st.imported)
	}
	in.Reason = strings.Repeat("я", 201)
	if _, err := s.Import(context.Background(), in, 1); !errors.Is(err, services.ErrInvalid) {
		t.Fatalf("long reason: %v", err)
	}
}

func ones(n int) []float64 {
	w := make([]float64, n)
	for i := range w {
		w[i] = 1
	}
	return w
}

func TestSplit(t *testing.T) {
	st := &stub{}
	s := New(st, "UTC")
	stores := []models.SalesPlanSplitStore{{StoreID: store, Weights: ones(28)}}
	for name, in := range map[string]models.SalesPlanSplit{
		"method":      {Year: 2027, Month: 2, Method: "x", Stores: stores},
		"no stores":   {Year: 2027, Month: 2, Method: "even"},
		"days":        {Year: 2027, Month: 2, Method: "even", Stores: []models.SalesPlanSplitStore{{StoreID: store, Weights: ones(31)}}},
		"zero":        {Year: 2027, Month: 2, Method: "even", Stores: []models.SalesPlanSplitStore{{StoreID: store, Weights: make([]float64, 28)}}},
		"negative":    {Year: 2027, Month: 2, Method: "custom", Stores: []models.SalesPlanSplitStore{{StoreID: store, Weights: append(ones(27), -1)}}},
		"too big":     {Year: 2027, Month: 2, Method: "custom", Stores: []models.SalesPlanSplitStore{{StoreID: store, Weights: append(ones(27), 101)}}},
		"week":        {Year: 2027, Month: 2, Method: "week", Week: ones(6), Stores: stores},
		"store":       {Year: 2027, Month: 2, Method: "even", Stores: []models.SalesPlanSplitStore{{StoreID: "x", Weights: ones(28)}}},
		"twice":       {Year: 2027, Month: 2, Method: "even", Stores: append(append([]models.SalesPlanSplitStore{}, stores...), stores...)},
		"month range": {Year: 2027, Month: 13, Method: "even", Stores: stores},
	} {
		if err := s.Split(context.Background(), in, 1); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if st.calls != 0 {
		t.Fatalf("invalid splits reached the storage: %d", st.calls)
	}
	// The coefficients of the week are kept for "week" only.
	if err := s.Split(context.Background(), models.SalesPlanSplit{Year: 2027, Month: 2, Method: "even", Week: ones(7), Stores: stores}, 1); err != nil || st.split.Week != nil {
		t.Fatalf("even: %v %+v", err, st.split)
	}
	if err := s.Split(context.Background(), models.SalesPlanSplit{Year: 2027, Month: 2, Method: "week", Week: ones(7), Stores: stores}, 1); err != nil || len(st.split.Week) != 7 {
		t.Fatalf("week: %v %+v", err, st.split)
	}
}

func TestGenerate(t *testing.T) {
	st := &stub{}
	s := New(st, "UTC")
	for name, in := range map[string]models.SalesPlanGenerate{
		"same month": {Year: 2027, Month: 3, BaseYear: 2027, BaseMonth: 3, K: 1, File: "x"},
		"k":          {Year: 2027, Month: 4, BaseYear: 2027, BaseMonth: 3, K: 0, File: "x"},
		"big k":      {Year: 2027, Month: 4, BaseYear: 2027, BaseMonth: 3, K: 11, File: "x"},
		"no label":   {Year: 2027, Month: 4, BaseYear: 2027, BaseMonth: 3, K: 1},
		"override":   {Year: 2027, Month: 4, BaseYear: 2027, BaseMonth: 3, K: 1, File: "x", Overrides: map[string]float64{store: -1}},
		"store":      {Year: 2027, Month: 4, BaseYear: 2027, BaseMonth: 3, K: 1, File: "x", Stores: []string{"x"}},
		"base month": {Year: 2027, Month: 4, BaseYear: 2027, BaseMonth: 0, K: 1, File: "x"},
	} {
		if _, _, err := s.Generate(context.Background(), in, 1); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	ok := models.SalesPlanGenerate{Year: 2027, Month: 4, BaseYear: 2027, BaseMonth: 3, K: 1.05, File: " от марта ", Overrides: map[string]float64{store: 1.1}}
	if id, n, err := s.Generate(context.Background(), ok, 1); err != nil || id != 3 || n != 2 || st.gen.File != "от марта" || st.gen.Stores == nil || st.gen.Overrides[store] != 1.1 {
		t.Fatalf("generate: %v %v %v %+v", id, n, err, st.gen)
	}
	if v, err := s.Weekdays(context.Background()); err != nil || v.Weeks != 8 {
		t.Fatalf("weekdays: %+v %v", v, err)
	}
}
