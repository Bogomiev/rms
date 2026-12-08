package postgres

import (
	"context"
	"testing"
	"time"

	"rms/internal/domain/models"
)

// The activity of the sellers: the latest action of the day stays; the monitoring shows it, a seller with actions but
// no badge scanned that day too; at the end of the day the sellers still in go out at their last action (at least the
// time they came in), the ones gone out stay as they are.
func TestSellerActivityAndClose(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const store = "00000000-0000-0000-0000-0000000000e1"
	if _, err := s.db.Exec(`INSERT INTO stores(id,code,name,address) VALUES($1,'10070','70_Активность','')`, store); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	at := func(h, m int) *time.Time {
		v := today.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
		return &v
	}
	if now.Sub(today) < 3*time.Hour {
		t.Skip("the test needs three hours of today behind")
	}
	// Ольга came in at 00:10 and acted at 00:40 and 01:20 (an earlier report later keeps the latest); Кирилл came in
	// at 00:15, acted at 00:30 and went out at 00:50; Ирина scanned no badge today but acted at 02:00.
	for _, e := range []models.SellerEvent{
		{StoreID: store, SellerID: "1", SellerName: "Ольга", Kind: "in", At: at(0, 10)},
		{StoreID: store, SellerID: "2", SellerName: "Кирилл", Kind: "in", At: at(0, 15)},
		{StoreID: store, SellerID: "2", SellerName: "Кирилл", Kind: "out", At: at(0, 50)},
	} {
		if err := s.AddSellerEvent(ctx, e, 0, "UTC"); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range []models.SellerEvent{
		{StoreID: store, SellerID: "1", SellerName: "Ольга", At: at(0, 40)},
		{StoreID: store, SellerID: "1", SellerName: "Ольга", At: at(1, 20)},
		{StoreID: store, SellerID: "1", SellerName: "Ольга", At: at(1, 0)},
		{StoreID: store, SellerID: "2", SellerName: "Кирилл", At: at(0, 30)},
		{StoreID: store, SellerID: "3", SellerName: "Ирина", At: at(2, 0)},
	} {
		if err := s.AddSellerActivity(ctx, e, "UTC"); err != nil {
			t.Fatal(err)
		}
	}
	sellers := func() map[string]models.StoreMonitorSeller {
		v, err := s.StoreMonitor(ctx, "UTC", "today")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]models.StoreMonitorSeller{}
		for _, st := range v.Stores {
			if st.StoreID == store {
				for _, x := range st.Sellers {
					out[x.SellerID] = x
				}
			}
		}
		return out
	}
	got := sellers()
	if got["1"].Active != "01:20" || got["1"].Out != "" || got["2"].Active != "00:30" || got["2"].Out != "00:50" ||
		got["3"].Name != "Ирина" || got["3"].In != "" || got["3"].Active != "02:00" {
		t.Fatalf("sellers: %+v", got)
	}

	// The end of the day: Ольга goes out at her last action; Кирилл is out already; Ирина has no «in» to close.
	n, err := s.CloseSellers(ctx, "UTC")
	if err != nil || n != 1 {
		t.Fatalf("closed %d: %v", n, err)
	}
	if got = sellers(); got["1"].Out != "01:20" || got["2"].Out != "00:50" {
		t.Fatalf("after closing: %+v", got)
	}
	if n, err = s.CloseSellers(ctx, "UTC"); err != nil || n != 0 {
		t.Fatalf("closed again %d: %v", n, err)
	}
	// A seller with no action goes out at the time of coming in.
	if err = s.AddSellerEvent(ctx, models.SellerEvent{StoreID: store, SellerID: "4", SellerName: "Без действий", Kind: "in", At: at(2, 30)}, 0, "UTC"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CloseSellers(ctx, "UTC"); err != nil {
		t.Fatal(err)
	}
	if got = sellers(); got["4"].In != "02:30" || got["4"].Out != "02:30" {
		t.Fatalf("no action: %+v", got["4"])
	}
}
