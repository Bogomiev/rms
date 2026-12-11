package postgres

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

// The monitoring gives every open store its sales today against the plan, the last receipt, the usual pace and the
// tasks of the day; a store closed in 1C is left out.
func TestStoreMonitor(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const store, quiet, closed = "00000000-0000-0000-0000-0000000000b1", "00000000-0000-0000-0000-0000000000b2", "00000000-0000-0000-0000-0000000000b3"
	if _, err := s.db.Exec(`INSERT INTO stores(id,code,name,address) VALUES($1,'10055','55_ТЦ Троицк','Троицк'),($2,'10056','56_Тихий',''),($3,'8061','ЯЯЯ_8061_Куусинена','')`, store, quiet, closed); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	at := func(day time.Time, h int) string { return day.Add(time.Duration(h) * time.Hour).Format("2006-01-02 15:04:05") }
	for _, q := range []struct {
		sql  string
		args []any
	}{
		// Today: two receipts in the store, one in the closed store; three earlier days for the usual pace.
		{`INSERT INTO receipts(id,store_id,date,number_items,amount) VALUES(gen_random_uuid(),$1,$3,5,1000.50),(gen_random_uuid(),$1,$3,3,500),(gen_random_uuid(),$2,$3,9,9999)`,
			[]any{store, closed, at(today, 0)}},
		{`INSERT INTO receipts(id,store_id,date,number_items,amount) VALUES(gen_random_uuid(),$1,$2,1,100),(gen_random_uuid(),$1,$3,1,100),(gen_random_uuid(),$1,$4,1,100)`,
			[]any{store, at(today.AddDate(0, 0, -1), 0), at(today.AddDate(0, 0, -2), 0), at(today.AddDate(0, 0, -3), 0)}},
		{`INSERT INTO ecom_orders(id,store_id,status,delivery_date,number_items,amount) VALUES(gen_random_uuid(),$1,'Доставлен',$2,4,800),(gen_random_uuid(),$1,'Отменен',$2,2,300)`,
			[]any{store, today.Format("2006-01-02")}},
		{`INSERT INTO sales_plans(year,month,store_id,amount,file_amount) VALUES($1,$2,$3,$4,$4)`, []any{today.Year(), int(today.Month()), store, 3_100_000}},
		{`INSERT INTO task_types(name,short_name,service) VALUES('Инкассация','Инкассация','cash_collection')`, nil},
		{`INSERT INTO tasks(type_id,store_id,start,status) SELECT id,$1,$2::timestamp,'completed' FROM task_types WHERE service='cash_collection'`, []any{store, at(today, 0)}},
		// The tasks the store added by hand (today and yesterday) are not shown.
		{`INSERT INTO tasks(type_id,store_id,start,status,manual) SELECT id,$1,$2::timestamp,'new',true FROM task_types WHERE service='cash_collection'`, []any{store, at(today, 0)}},
		{`INSERT INTO tasks(type_id,store_id,start,status,manual) SELECT id,$1,$2::timestamp,'completed',true FROM task_types WHERE service='cash_collection'`, []any{store, at(today.AddDate(0, 0, -1), 0)}},
	} {
		if _, err := s.db.Exec(q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	v, err := s.StoreMonitor(ctx, "UTC", "today")
	if err != nil {
		t.Fatal(err)
	}
	if v.Date != today.Format("2006-01-02") || v.Now == "" {
		t.Fatalf("day: %+v", v)
	}
	byID := map[string]models.StoreMonitorStore{}
	for _, x := range v.Stores {
		byID[x.StoreID] = x
	}
	if _, ok := byID[closed]; ok {
		t.Fatal("closed store listed")
	}
	a, b := byID[store], byID[quiet]
	days := time.Date(today.Year(), today.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if a.Retail != (models.SalesChannel{Sum: 1500.5, Count: 2, Lines: 8}) || a.Ecom != (models.SalesChannel{Sum: 800, Count: 1, Lines: 4}) || a.LastReceipt != "00:00" ||
		a.Plan == nil || *a.Plan != 3_100_000/float64(days) || a.Pace == nil || *a.Pace != 1 || a.Address != "Троицк" {
		t.Fatalf("store: %+v", a)
	}
	if len(a.Tasks) != 1 || a.Tasks[0].Service != "cash_collection" || a.Tasks[0].Status != "completed" || a.Tasks[0].Pending != nil {
		t.Fatalf("tasks: %+v", a.Tasks)
	}
	if b.StoreID != quiet || b.Plan != nil || b.Retail.Count != 0 || b.LastReceipt != "" || b.Pace != nil || len(b.Tasks) != 0 || len(b.Sellers) != 0 {
		t.Fatalf("quiet store: %+v", b)
	}

	// The sellers: the first came in, went out and came back; the second came in and went out; an unknown store is not found.
	var user int64
	if err = s.db.QueryRow("INSERT INTO users(name,user_token,password) VALUES('Продавец','seller','x') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	for _, e := range []models.SellerEvent{{StoreID: store, SellerID: "1", SellerName: "Ольга Петрова", Kind: "in"}, {StoreID: store, SellerID: "2", SellerName: "Кирилл Лосев", Kind: "in"},
		{StoreID: store, SellerID: "2", SellerName: "Кирилл Лосев", Kind: "out"}, {StoreID: store, SellerID: "1", SellerName: "Ольга Петрова", Kind: "out"}, {StoreID: store, SellerID: "1", SellerName: "Ольга Петрова", Kind: "in"}} {
		if err = s.AddSellerEvent(ctx, e, user, "UTC"); err != nil {
			t.Fatal(err)
		}
	}
	// A seller chosen before the site sent the events: in at the time of the scan.
	scanned := time.Date(now.Year(), now.Month(), now.Day(), 0, 1, 0, 0, time.UTC)
	if err = s.AddSellerEvent(ctx, models.SellerEvent{StoreID: quiet, SellerID: "3", SellerName: "Ирина Ким", Kind: "in", At: &scanned}, user, "UTC"); err != nil {
		t.Fatal(err)
	}
	if err = s.AddSellerEvent(ctx, models.SellerEvent{StoreID: "00000000-0000-0000-0000-0000000000ff", SellerID: "1", Kind: "in"}, user, "UTC"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown store: %v", err)
	}
	if v, err = s.StoreMonitor(ctx, "UTC", "today"); err != nil {
		t.Fatal(err)
	}
	for _, x := range v.Stores {
		if x.StoreID == quiet && (len(x.Sellers) != 1 || x.Sellers[0].In != "00:01") {
			t.Fatalf("seller chosen before: %+v", x.Sellers)
		}
		if x.StoreID == store && (len(x.Sellers) != 2 || x.Sellers[0].Name != "Ольга Петрова" || x.Sellers[0].In == "" || x.Sellers[0].Out != "" || x.Sellers[1].Out == "") {
			t.Fatalf("sellers: %+v", x.Sellers)
		}
	}

	// Yesterday: the day as a whole — no sales, no pace, no tasks and sellers of today.
	y, err := s.StoreMonitor(ctx, "UTC", "yesterday")
	if err != nil || y.Day != "yesterday" || y.Date != today.AddDate(0, 0, -1).Format("2006-01-02") {
		t.Fatalf("yesterday: %+v %v", y.Date, err)
	}
	for _, x := range y.Stores {
		if x.StoreID == store && (x.Retail.Sum != 100 || x.Pace != nil || len(x.Tasks) != 0 || len(x.Sellers) != 0) {
			t.Fatalf("yesterday store: %+v", x)
		}
	}

	// The month: the sales since the 1st with today against the plan of those days; the plan of the month; no tasks
	// and sellers. The earlier receipts count only within this month.
	m, err := s.StoreMonitor(ctx, "UTC", "month")
	if err != nil || m.Day != "month" || m.Date != today.Format("2006-01-02") || m.From != today.Format("2006-01")+"-01" {
		t.Fatalf("month: %+v %v", m, err)
	}
	retail, count := 1500.5, 2
	for k := 1; k <= 3; k++ {
		if today.AddDate(0, 0, -k).Month() == today.Month() {
			retail, count = retail+100, count+1
		}
	}
	for _, x := range m.Stores {
		if x.StoreID != store {
			continue
		}
		toDate := 3_100_000 / float64(days) * float64(today.Day())
		if x.Retail.Sum != retail || x.Retail.Count != count || x.Ecom.Sum != 800 || x.LastReceipt != "00:00" || x.Plan == nil || math.Abs(*x.Plan-toDate) > 0.01 ||
			x.MonthPlan == nil || math.Abs(*x.MonthPlan-3_100_000) > 0.01 || x.Pace == nil || math.Abs(*x.Pace-1) > 1e-9 || len(x.Tasks) != 0 || len(x.Sellers) != 0 {
			t.Fatalf("month store: %+v", x)
		}
	}

	// The favourite stores of a user: replaced as a whole, an unknown store left out.
	if err = s.SetFavoriteStores(ctx, user, []string{store, quiet, "00000000-0000-0000-0000-0000000000ff"}); err != nil {
		t.Fatal(err)
	}
	if err = s.SetFavoriteStores(ctx, user, []string{quiet}); err != nil {
		t.Fatal(err)
	}
	if fav, err := s.FavoriteStores(ctx, user); err != nil || len(fav) != 1 || fav[0] != quiet {
		t.Fatalf("favourites: %v %v", fav, err)
	}
}

// The monitoring tells whether the retail sales report (ОРП) of yesterday is in for every store that sold yesterday —
// in the views of today and yesterday, not of the month.
func TestStoreMonitorReport(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const done, missing, quiet = "00000000-0000-0000-0000-0000000000b1", "00000000-0000-0000-0000-0000000000b2", "00000000-0000-0000-0000-0000000000b3"
	if _, err := s.db.Exec(`INSERT INTO stores(id,code,name,address) VALUES($1,'10055','55_С отчётом',''),($2,'10056','56_Без отчёта',''),($3,'10057','57_Без продаж','')`, done, missing, quiet); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	yesterday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
	if _, err := s.db.Exec(`INSERT INTO receipts(id,store_id,date,number_items,amount) VALUES(gen_random_uuid(),$1,$3::timestamp,1,100),(gen_random_uuid(),$2,$3::timestamp,1,100)`,
		done, missing, yesterday.Add(12*time.Hour).Format(time.DateTime)); err != nil {
		t.Fatal(err)
	}
	// The report of the shift of yesterday closed after midnight; one of the store without sales for the day before.
	if _, err := s.db.Exec(`INSERT INTO retail_sales_reports(store_id,number,date,shift_date,amount) VALUES($1,'1',$2::timestamp,$3::date,100),($4,'2',$2::timestamp,$5::date,100)`,
		done, yesterday.Add(25*time.Hour).Format(time.DateTime), yesterday.Format(time.DateOnly), missing, yesterday.AddDate(0, 0, -1).Format(time.DateOnly)); err != nil {
		t.Fatal(err)
	}
	for _, period := range []string{"today", "yesterday", "month"} {
		m, err := s.StoreMonitor(ctx, "UTC", period)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, v := range m.Stores {
			switch {
			case v.Report == nil:
				got[v.StoreID] = "none"
			case *v.Report:
				got[v.StoreID] = "in"
			default:
				got[v.StoreID] = "missing"
			}
		}
		want := map[string]string{done: "in", missing: "missing", quiet: "none"}
		if period == "month" {
			want = map[string]string{done: "none", missing: "none", quiet: "none"}
		}
		for id, w := range want {
			if got[id] != w {
				t.Fatalf("%s: %s is %q, want %q", period, id, got[id], w)
			}
		}
	}
}
