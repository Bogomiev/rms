package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

func TestSalesPlans(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const tz = "UTC"
	const first, second, third = "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002", "00000000-0000-0000-0000-000000000003"
	if _, err := s.db.Exec(`INSERT INTO stores(id,code,name,address) VALUES($1,'10010','10_Вторая',''),($2,'10002','02_Первая',''),($3,'1101','1101_Сочи','')`, second, first, third); err != nil {
		t.Fatal(err)
	}
	var admin int64
	if err := s.db.QueryRow("INSERT INTO users(name,user_token,password) VALUES('Мельникова','admin2','x') RETURNING id").Scan(&admin); err != nil {
		t.Fatal(err)
	}
	amount := func(v int64) *int64 { return &v }

	// A month without an upload cannot be edited.
	if _, err := s.EditSalesPlan(ctx, models.SalesPlanEdit{Year: 2027, Month: 3, StoreID: first, Amount: amount(1000)}, admin, tz); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("edit without a plan: %v", err)
	}
	// An unknown store is not found and nothing is saved.
	if _, err := s.ImportSalesPlan(ctx, models.SalesPlanImport{Year: 2027, Month: 3, File: "x.xlsx", Rows: []models.SalesPlanRow{{StoreID: "00000000-0000-0000-0000-0000000000ff", Amount: 1}}}, admin, tz); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown store: %v", err)
	}
	old, err := s.ImportSalesPlan(ctx, models.SalesPlanImport{Year: 2027, Month: 3, File: "черновик.xlsx", Rows: []models.SalesPlanRow{{StoreID: first, Amount: 4_000_000}}}, admin, tz)
	if err != nil {
		t.Fatal(err)
	}
	// A new upload replaces the month as a whole.
	if _, err = s.ImportSalesPlan(ctx, models.SalesPlanImport{Year: 2027, Month: 3, File: "План март.xlsx", Rows: []models.SalesPlanRow{{StoreID: first, Amount: 3_100_000}, {StoreID: second, Amount: 2_000_000}}}, admin, tz); err != nil {
		t.Fatal(err)
	}
	// A hand edit keeps the file amount; back to it, the plan is no longer edited; a store not in the file gets one.
	if before, err := s.EditSalesPlan(ctx, models.SalesPlanEdit{Year: 2027, Month: 3, StoreID: first, Amount: amount(3_300_000)}, admin, tz); err != nil || *before != 3_100_000 {
		t.Fatalf("edit: %v %v", before, err)
	}
	if _, err = s.EditSalesPlan(ctx, models.SalesPlanEdit{Year: 2027, Month: 3, StoreID: second}, admin, tz); err != nil {
		t.Fatal(err)
	}
	if _, err = s.EditSalesPlan(ctx, models.SalesPlanEdit{Year: 2027, Month: 3, StoreID: third, Amount: amount(900_000)}, admin, tz); err != nil {
		t.Fatal(err)
	}
	y, err := s.SalesPlanYear(ctx, 2027, tz)
	if err != nil || len(y.Stores) != 3 || y.Stores[0].ID != first || y.Stores[1].ID != second || y.Stores[2].ID != third || len(y.Months) != 12 || y.Current == "" {
		t.Fatalf("year: %+v %v", y, err)
	}
	if y.Months[1] != nil || y.Months[2] == nil || y.Months[2].File != "План март.xlsx" || y.Months[2].Stores != 2 || y.Months[2].Amount != 5_100_000 || y.Months[2].User != "Мельникова" || !y.Months[2].Active {
		t.Fatalf("month: %+v", y.Months[2])
	}
	plans := map[string]models.SalesPlan{}
	for _, p := range y.Plans {
		plans[p.StoreID] = p
	}
	if p := plans[first]; len(y.Plans) != 3 || p.Month != 3 || *p.Amount != 3_300_000 || *p.FileAmount != 3_100_000 || p.EditedBy != "Мельникова" || p.EditedAt == "" {
		t.Fatalf("edited plan: %+v", y.Plans)
	}
	if p := plans[second]; p.Amount != nil || *p.FileAmount != 2_000_000 || p.EditedBy == "" {
		t.Fatalf("removed plan: %+v", p)
	}
	if p := plans[third]; *p.Amount != 900_000 || p.FileAmount != nil {
		t.Fatalf("plan out of the file: %+v", p)
	}
	if _, err = s.EditSalesPlan(ctx, models.SalesPlanEdit{Year: 2027, Month: 3, StoreID: first, Amount: amount(3_100_000)}, admin, tz); err != nil {
		t.Fatal(err)
	}
	// Removing the plan of a store that was not in the file drops its row.
	if _, err = s.EditSalesPlan(ctx, models.SalesPlanEdit{Year: 2027, Month: 3, StoreID: third}, admin, tz); err != nil {
		t.Fatal(err)
	}
	y, _ = s.SalesPlanYear(ctx, 2027, tz)
	if len(y.Plans) != 2 || y.Plans[0].StoreID != first && y.Plans[1].StoreID != first {
		t.Fatalf("after edits: %+v", y.Plans)
	}
	for _, p := range y.Plans {
		if p.StoreID == first && (p.EditedBy != "" || *p.Amount != 3_100_000) {
			t.Fatalf("back to the file amount: %+v", p)
		}
	}
	// The journal: the latest first; only the last file upload of the month is in force.
	log, err := s.SalesPlanLog(ctx, 2027)
	if err != nil || len(log) != 7 || log[0].Kind != "edit" || log[0].StoreName != "1101_Сочи" || *log[0].OldAmount != 900_000 || log[0].NewAmount != nil {
		t.Fatalf("log: %+v %v", log, err)
	}
	for _, e := range log {
		if e.Kind == "file" && e.Active != (e.ID != old) {
			t.Fatalf("active upload: %+v", e)
		}
	}
	// A new upload drops the edits of the month.
	if _, err = s.ImportSalesPlan(ctx, models.SalesPlanImport{Year: 2027, Month: 3, File: "again.xlsx", Rows: []models.SalesPlanRow{{StoreID: third, Amount: 500}}}, admin, tz); err != nil {
		t.Fatal(err)
	}
	if y, _ = s.SalesPlanYear(ctx, 2027, tz); len(y.Plans) != 1 || y.Plans[0].StoreID != third || y.Plans[0].EditedBy != "" {
		t.Fatalf("replaced: %+v", y.Plans)
	}
}

func TestDayPlan(t *testing.T) {
	dec := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	periods := []models.SalesPlanPeriod{{From: 1, To: 17, Amount: 315}, {From: 18, To: 31, Amount: 685}}
	// The share of the period in the plan in force (an edited plan keeps the shape of the file), over its days.
	for _, tc := range []struct {
		amount  int64
		periods []models.SalesPlanPeriod
		day     int
		want    float64
	}{
		{3100, nil, 5, 100}, {1000, periods, 1, 315.0 / 17}, {1000, periods, 17, 315.0 / 17}, {1000, periods, 18, 685.0 / 14}, {2000, periods, 31, 2 * 685.0 / 14},
		// Periods that leave the day out: evenly over the month.
		{3100, []models.SalesPlanPeriod{{From: 1, To: 10, Amount: 5}}, 20, 100},
	} {
		if got := DayPlan(tc.amount, tc.periods, dec(tc.day)); got != tc.want {
			t.Fatalf("%+v: %v", tc, got)
		}
	}
}

func TestStoreSales(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const tz = "UTC"
	const store, other = "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002"
	if _, err := s.db.Exec(`INSERT INTO stores(id,code,name,address) VALUES($1,'10055','55_ТЦ Троицк',''),($2,'10056','56_Другой','')`, store, other); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	yesterday := today.AddDate(0, 0, -1)
	at := func(day time.Time, h int) string { return day.Add(time.Duration(h) * time.Hour).Format("2006-01-02 15:04:05") }
	for _, q := range []struct {
		sql  string
		args []any
	}{
		// Today: two receipts in the store and one in another store; yesterday: one receipt.
		{`INSERT INTO receipts(id,store_id,date,number_items,amount) VALUES(gen_random_uuid(),$1,$3,5,1000.50),(gen_random_uuid(),$1,$4,3,500),(gen_random_uuid(),$2,$3,9,9999),(gen_random_uuid(),$1,$5,7,2000)`,
			[]any{store, other, at(today, 0), at(today, 0), at(yesterday, 12)}},
		// E-com by the delivery date; a cancelled order is not a sale.
		{`INSERT INTO ecom_orders(id,store_id,status,delivery_date,number_items,amount) VALUES(gen_random_uuid(),$1,'Доставлен',$2,4,800),(gen_random_uuid(),$1,'Отменен',$2,2,300),(gen_random_uuid(),$1,'Собран',$3,1,100)`,
			[]any{store, today.Format("2006-01-02"), yesterday.Format("2006-01-02")}},
		{`INSERT INTO retail_sales_reports(store_id,date,shift_date) VALUES($1,$2,$3)`, []any{store, at(yesterday, 23), yesterday.Format("2006-01-02")}},
		{`INSERT INTO sales_plan_uploads(year,month,kind,at) VALUES($1,$2,'file',now())`, []any{today.Year(), int(today.Month())}},
		{`INSERT INTO sales_plans(year,month,store_id,amount,file_amount) VALUES($1,$2,$3,$4,$4)`, []any{today.Year(), int(today.Month()), store, 3_100_000}},
	} {
		if _, err := s.db.Exec(q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	v, err := s.StoreSales(ctx, store, tz)
	if err != nil {
		t.Fatal(err)
	}
	if v.Today.Date != today.Format("2006-01-02") || v.Today.Retail != (models.SalesChannel{Sum: 1500.5, Count: 2, Lines: 8}) || v.Today.Ecom != (models.SalesChannel{Sum: 800, Count: 1, Lines: 4}) || v.Today.Report != nil || v.LastReceipt != "00:00" || v.Now == "" {
		t.Fatalf("today: %+v", v)
	}
	days := time.Date(today.Year(), today.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if v.Today.Plan == nil || *v.Today.Plan != 3_100_000/float64(days) {
		t.Fatalf("plan of the day: %v", v.Today.Plan)
	}
	if v.Yesterday.Retail.Sum != 2000 || v.Yesterday.Ecom.Count != 1 || v.Yesterday.Report == nil || !*v.Yesterday.Report {
		t.Fatalf("yesterday: %+v", v.Yesterday)
	}
	// Too little history for the usual pace.
	if v.Pace != nil {
		t.Fatalf("pace: %v", *v.Pace)
	}
	o, err := s.StoreSales(ctx, other, tz)
	if err != nil || o.Today.Plan != nil || o.Today.Retail.Count != 1 || o.Yesterday.Report == nil || *o.Yesterday.Report {
		t.Fatalf("other store: %+v %v", o, err)
	}
	if _, err = s.StoreSales(ctx, "00000000-0000-0000-0000-0000000000ff", tz); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown store: %v", err)
	}
	// The periods of the file: the plan of the day follows the period of today.
	var admin int64
	if err = s.db.QueryRow("INSERT INTO users(name,user_token,password) VALUES('Админ','plans','x') RETURNING id").Scan(&admin); err != nil {
		t.Fatal(err)
	}
	periods := []models.SalesPlanPeriod{{From: 1, To: 15, Amount: 1_000_000}, {From: 16, To: days, Amount: 2_100_000}}
	if _, err = s.ImportSalesPlan(ctx, models.SalesPlanImport{Year: today.Year(), Month: int(today.Month()), File: "p.xlsx", Rows: []models.SalesPlanRow{{StoreID: store, Amount: 3_100_000, Periods: periods}}}, admin, tz); err != nil {
		t.Fatal(err)
	}
	if v, err = s.StoreSales(ctx, store, tz); err != nil || v.Today.Plan == nil || *v.Today.Plan != DayPlan(3_100_000, periods, today) {
		t.Fatalf("plan of the day by periods: %+v %v", v.Today.Plan, err)
	}
	year, err := s.SalesPlanYear(ctx, today.Year(), tz)
	if err != nil || len(year.Plans) != 1 || len(year.Plans[0].Periods) != 2 || year.Plans[0].Periods[1] != periods[1] {
		t.Fatalf("periods of the year: %+v %v", year.Plans, err)
	}
	// The month by day: the plan of every day by the periods, the sales of the days by channel (a cancelled order
	// aside); the other store has sales but no plan.
	month, err := s.SalesPlanDays(ctx, today.Year(), int(today.Month()), tz)
	if err != nil || month.Days != days || month.Current != today.Format("2006-01-02") || len(month.Stores) != 2 {
		t.Fatalf("days of the month: %+v %v", month, err)
	}
	m, o2 := month.Stores[0], month.Stores[1]
	if m.StoreID != store || len(m.Plan) != days || m.Plan[0] != DayPlan(3_100_000, periods, today.AddDate(0, 0, 1-today.Day())) || m.Plan[days-1] != DayPlan(3_100_000, periods, today.AddDate(0, 0, days-today.Day())) {
		t.Fatalf("plan by day: %+v", m.Plan)
	}
	if m.Retail[today.Day()-1] != 1500.5 || m.Ecom[today.Day()-1] != 800 {
		t.Fatalf("sales of today: %v %v", m.Retail, m.Ecom)
	}
	if yesterday.Month() == today.Month() && (m.Retail[yesterday.Day()-1] != 2000 || m.Ecom[yesterday.Day()-1] != 100) {
		t.Fatalf("sales of yesterday: %v %v", m.Retail, m.Ecom)
	}
	if o2.StoreID != other || o2.Plan != nil || o2.Retail[today.Day()-1] != 9999 {
		t.Fatalf("other store by day: %+v", o2)
	}
	if empty, err := s.SalesPlanDays(ctx, 2001, 2, tz); err != nil || empty.Days != 28 || len(empty.Stores) != 0 {
		t.Fatalf("empty month: %+v %v", empty, err)
	}
	// The month of one store (the store card): the same days, of that store only.
	one, err := s.StoreDaysSales(ctx, store, tz)
	if err != nil || one.StoreID != store || one.Days != days || one.Current != month.Current || len(one.Plan) != days || one.Plan[0] != m.Plan[0] || one.Retail[today.Day()-1] != 1500.5 || one.Ecom[today.Day()-1] != 800 {
		t.Fatalf("days of the store: %+v %v", one, err)
	}
	if one, err = s.StoreDaysSales(ctx, other, tz); err != nil || one.Plan != nil || len(one.Retail) != days || one.Retail[today.Day()-1] != 9999 {
		t.Fatalf("days of the other store: %+v %v", one, err)
	}
	if _, err = s.StoreDaysSales(ctx, "00000000-0000-0000-0000-0000000000ff", tz); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("days of an unknown store: %v", err)
	}
}
