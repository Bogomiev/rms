package postgres

import (
	"context"
	"errors"
	"testing"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

func TestSplitPlan(t *testing.T) {
	// The days add up to the plan; the rest of the rounding goes to the largest day.
	v := SplitPlan(1000, []float64{1, 1, 1})
	if v[0]+v[1]+v[2] != 1000 || v[0] != 334 || v[1] != 333 {
		t.Fatalf("even: %v", v)
	}
	if v = SplitPlan(1001, []float64{1, 2, 0}); v[0] != 333 || v[1] != 668 || v[2] != 0 {
		t.Fatalf("weights: %v", v)
	}
	if v = SplitPlan(500, []float64{0, 0}); v[0] != 0 || v[1] != 0 {
		t.Fatalf("no weights: %v", v)
	}
	// Coefficients that do not cover the month leave the periods of the file or the even plan.
	if p := MonthPlan(3_100_000, nil, []float64{1, 2}, 2026, 12); len(p) != 31 || p[0] != 100_000 {
		t.Fatalf("month plan: %v", p)
	}
}

func TestSalesPlanSplitAndGenerate(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const tz = "UTC"
	const first, second = "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002"
	if _, err := s.db.Exec(`INSERT INTO stores(id,code,name,address) VALUES($1,'10001','01_Первая',''),($2,'10002','02_Вторая','')`, first, second); err != nil {
		t.Fatal(err)
	}
	var admin int64
	if err := s.db.QueryRow("INSERT INTO users(name,user_token,password) VALUES('Админ','split','x') RETURNING id").Scan(&admin); err != nil {
		t.Fatal(err)
	}
	amount := func(v int64) *int64 { return &v }
	rows := func(a, b int64) []models.SalesPlanRow {
		return []models.SalesPlanRow{{StoreID: first, Amount: a}, {StoreID: second, Amount: b}}
	}

	// A closed month: no edits, splits or forming; an upload needs the confirmation and keeps its reason.
	if _, err := s.ImportSalesPlan(ctx, models.SalesPlanImport{Year: 2020, Month: 5, File: "old.xlsx", Rows: rows(1000, 2000)}, admin, tz); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("closed month without the confirmation: %v", err)
	}
	if _, err := s.ImportSalesPlan(ctx, models.SalesPlanImport{Year: 2020, Month: 5, File: "old.xlsx", Rows: rows(1000, 2000), ConfirmPast: true, Reason: "решение директора"}, admin, tz); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EditSalesPlan(ctx, models.SalesPlanEdit{Year: 2020, Month: 5, StoreID: first, Amount: amount(5000)}, admin, tz); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("edit of a closed month: %v", err)
	}
	closedSplit := models.SalesPlanSplit{Year: 2020, Month: 5, Method: "even", Stores: []models.SalesPlanSplitStore{{StoreID: first, Weights: make([]float64, 31)}}}
	if err := s.SplitSalesPlan(ctx, closedSplit, admin, tz); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("split of a closed month: %v", err)
	}
	if _, _, err := s.GenerateSalesPlan(ctx, models.SalesPlanGenerate{Year: 2020, Month: 6, BaseYear: 2020, BaseMonth: 5, K: 1, File: "x", Stores: []string{}}, admin, tz); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("forming a closed month: %v", err)
	}
	log, err := s.SalesPlanLog(ctx, 2020)
	if err != nil || len(log) != 1 || log[0].Reason != "решение директора" || !log[0].Retro {
		t.Fatalf("upload of a closed month: %+v %v", log, err)
	}

	// A month to come (March 2027: 31 days, the 1st is a Monday) split by the days of the week.
	if _, err = s.ImportSalesPlan(ctx, models.SalesPlanImport{Year: 2027, Month: 3, File: "март.xlsx", Rows: rows(3_100_000, 6_200_000)}, admin, tz); err != nil {
		t.Fatal(err)
	}
	if log, _ = s.SalesPlanLog(ctx, 2027); len(log) != 1 || log[0].Retro || log[0].Reason != "" {
		t.Fatalf("upload ahead: %+v", log)
	}
	week := []float64{1, 1, 1, 1, 1, 2, 2}
	split := models.SalesPlanSplit{Year: 2027, Month: 3, Method: "week", Week: week, Stores: []models.SalesPlanSplitStore{{StoreID: first, Weights: weekWeights(week, 2027, 3)}}}
	if err = s.SplitSalesPlan(ctx, split, admin, tz); err != nil {
		t.Fatal(err)
	}
	// A store without a plan for the month is not found.
	noPlan := models.SalesPlanSplit{Year: 2027, Month: 4, Method: "even", Stores: []models.SalesPlanSplitStore{{StoreID: first, Weights: make([]float64, 30)}}}
	if err = s.SplitSalesPlan(ctx, noPlan, admin, tz); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("split without a plan: %v", err)
	}
	month, err := s.SalesPlanDays(ctx, 2027, 3, tz)
	if err != nil || len(month.Stores) != 2 {
		t.Fatalf("days: %+v %v", month, err)
	}
	var total float64
	for _, v := range month.Stores[0].Plan {
		total += v
	}
	// 23 weekdays and 8 weekend days: 23 + 16 = 39 shares of 3 100 000 (Saturday the 13th is twice Tuesday the 2nd; the rest of the rounding is on the 6th).
	if month.Stores[0].Method != "week" || total != 3_100_000 || month.Stores[0].Plan[12] != 2*month.Stores[0].Plan[1] || month.Stores[1].Method != "" || month.Stores[1].Plan[0] != 200_000 {
		t.Fatalf("plan by day: %+v", month.Stores)
	}
	y, err := s.SalesPlanYear(ctx, 2027, tz)
	if err != nil || len(y.Plans) != 2 || y.Plans[0].DayMethod != "week" || y.Plans[1].DayMethod != "" {
		t.Fatalf("split in the year: %+v %v", y.Plans, err)
	}
	// A new upload keeps the split: the days follow the new plan.
	if _, err = s.ImportSalesPlan(ctx, models.SalesPlanImport{Year: 2027, Month: 3, File: "март-2.xlsx", Rows: rows(3_900_000, 6_200_000)}, admin, tz); err != nil {
		t.Fatal(err)
	}
	if month, _ = s.SalesPlanDays(ctx, 2027, 3, tz); month.Stores[0].Method != "week" || month.Stores[0].Plan[1] != 100_000 || month.Stores[0].Plan[5] != 200_000 {
		t.Fatalf("split after a new upload: %v", month.Stores[0].Plan)
	}

	// April 2027 from March ×1,05 (the second store ×1,1), the split by the days of the week carried over.
	gen := models.SalesPlanGenerate{Year: 2027, Month: 4, BaseYear: 2027, BaseMonth: 3, K: 1.05, Overrides: map[string]float64{second: 1.1}, Stores: []string{}, Days: true, File: "Сформирован от марта 2027 ×1,05"}
	id, n, err := s.GenerateSalesPlan(ctx, gen, admin, tz)
	if err != nil || id == 0 || n != 2 {
		t.Fatalf("generate: %v %v %v", id, n, err)
	}
	april, err := s.SalesPlanYear(ctx, 2027, tz)
	if err != nil || april.Months[3] == nil || april.Months[3].File != gen.File || april.Months[3].Amount != 4_095_000+6_820_000 {
		t.Fatalf("formed month: %+v %v", april.Months[3], err)
	}
	days, err := s.SalesPlanDays(ctx, 2027, 4, tz)
	if err != nil || days.Stores[0].Method != "week" || days.Stores[1].Method != "" {
		t.Fatalf("formed split: %+v %v", days.Stores, err)
	}
	// April 1st 2027 is a Thursday, the 10th a Saturday.
	if days.Stores[0].Plan[9] != 2*days.Stores[0].Plan[0] {
		t.Fatalf("formed plan by day: %v", days.Stores[0].Plan)
	}
	// Chosen stores replace their own plans only.
	one := models.SalesPlanGenerate{Year: 2027, Month: 4, BaseYear: 2027, BaseMonth: 3, K: 1, Stores: []string{first}, File: "Сформирован от марта 2027 ×1,00"}
	if _, n, err = s.GenerateSalesPlan(ctx, one, admin, tz); err != nil || n != 1 {
		t.Fatalf("generate for a store: %v %v", n, err)
	}
	if april, _ = s.SalesPlanYear(ctx, 2027, tz); april.Months[3].Amount != 3_900_000+6_820_000 || april.Months[3].Stores != 2 {
		t.Fatalf("partly formed month: %+v", april.Months[3])
	}
	// Nothing to form from.
	empty := models.SalesPlanGenerate{Year: 2027, Month: 5, BaseYear: 2027, BaseMonth: 1, K: 1, Stores: []string{}, File: "x"}
	if _, _, err = s.GenerateSalesPlan(ctx, empty, admin, tz); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("empty base: %v", err)
	}
	// Too little history for the coefficients of the days of the week.
	if w, err := s.SalesWeekdays(ctx, tz); err != nil || w.Coef != nil || w.Weeks != 8 {
		t.Fatalf("weekdays: %+v %v", w, err)
	}
}
