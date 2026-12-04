package postgres

import (
	"context"
	"math"
	"testing"
	"time"

	"rms/internal/domain/models"
)

// The month of the network: the plans of the month, of today, of the days before today and before yesterday; the
// sales of today, of the days before today and before yesterday (receipts and e-com together); a closed store is out.
func TestSalesMonthData(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const store, closed = "00000000-0000-0000-0000-0000000000c1", "00000000-0000-0000-0000-0000000000c2"
	if _, err := s.db.Exec(`INSERT INTO stores(id,code,name,address) VALUES($1,'10055','55_ТЦ Троицк',''),($2,'8061','ЯЯЯ_8061','')`, store, closed); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	days := time.Date(today.Year(), today.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	at := func(d int) string { return today.AddDate(0, 0, -d).Format("2006-01-02 15:04:05") }
	exec := func(q string, args ...any) {
		if _, err := s.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO sales_plans(year,month,store_id,amount,file_amount) VALUES($1,$2,$3,$4,$4)`, today.Year(), int(today.Month()), store, 3_100_000)
	exec(`INSERT INTO receipts(id,store_id,date,number_items,amount) VALUES(gen_random_uuid(),$1,$2,1,1000),(gen_random_uuid(),$3,$2,1,5000)`, store, at(0), closed)
	exec(`INSERT INTO ecom_orders(id,store_id,status,delivery_date,number_items,amount) VALUES(gen_random_uuid(),$1,'Доставлен',$2,1,500)`, store, today.Format("2006-01-02"))
	wantPast, wantBefore := 0.0, 0.0
	if today.Day() >= 2 {
		exec(`INSERT INTO receipts(id,store_id,date,number_items,amount) VALUES(gen_random_uuid(),$1,$2,1,2000)`, store, at(1))
		wantPast += 2000
	}
	if today.Day() >= 3 {
		exec(`INSERT INTO receipts(id,store_id,date,number_items,amount) VALUES(gen_random_uuid(),$1,$2,1,4000)`, store, at(2))
		wantPast, wantBefore = wantPast+4000, 4000
	}
	v, err := s.SalesMonthData(ctx, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if v.Day != today.Day() || v.Days != days || v.Date != today.Format("2006-01-02") {
		t.Fatalf("day: %+v", v)
	}
	var got *models.SalesMonthStore
	for i := range v.Stores {
		if v.Stores[i].StoreID == closed {
			t.Fatal("closed store")
		}
		if v.Stores[i].StoreID == store {
			got = &v.Stores[i]
		}
	}
	daily := 3_100_000 / float64(days)
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.01 }
	if got == nil || !got.HasPlan || !near(got.PlanMonth, 3_100_000) || !near(got.PlanToday, daily) || !near(got.PlanPast, daily*float64(today.Day()-1)) ||
		!near(got.PlanBefore, daily*float64(max(today.Day()-2, 0))) || got.SumToday != 1500 || got.SumPast != wantPast || got.SumBefore != wantBefore {
		t.Fatalf("store: %+v", got)
	}
}
