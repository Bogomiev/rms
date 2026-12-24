package onec

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"rms/internal/domain/models"
)

type salesSpy struct {
	since []string
	sales []models.Sales
}

func (s *salesSpy) SaveSales(_ context.Context, sales models.Sales, since string) error {
	s.since = append(s.since, since)
	s.sales = append(s.sales, sales)
	return nil
}

const salesBody = `{"code":200,"extra":[{"a":[1,{"b":null}]}],"data":{
 "receipts":[{"id":"018e166f-4220-11f1-95f7-00155d1a2b22","amount":5,"date":"2026-12-24T10:00:00"}],
 "ordersItems":[{"order_id":"018e166f-4220-11f1-95f7-00155d1a2b22","amount":30005.06,"canceled":false,"line":1}],
 "receiptsItems":[],
 "orders":[{"id":"018e166f-4220-11f1-95f7-00155d1a2b22","number":"1","status":"READY","amount":30005.06}],
 "retailSalesReports":[]}}`

func salesService(t *testing.T, answer func(date string) (int, string)) (*Service, *salesSpy, *[]string) {
	t.Helper()
	dates := &[]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		date := r.URL.Query().Get("date")
		*dates = append(*dates, date)
		code, body := answer(date)
		w.WriteHeader(code)
		io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	svc, err := New(Config{BaseURL: server.URL, Timeout: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	spy := &salesSpy{}
	svc.ConfigureSales(spy)
	return svc, spy, dates
}

func TestSyncSalesPassesThePeriod(t *testing.T) {
	svc, spy, dates := salesService(t, func(string) (int, string) { return 200, salesBody })
	if err := svc.SyncSales(context.Background(), time.Date(2027, 1, 1, 16, 6, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	want := []string{"2026-12-31T00:00:00"}
	if !slices.Equal(*dates, want) || !slices.Equal(spy.since, want) {
		t.Fatalf("asked %v, saved %v", *dates, spy.since)
	}
	if v := spy.sales[0]; len(v.Orders) != 1 || len(v.OrderItems) != 1 || len(v.Receipts) != 1 {
		t.Fatalf("%+v", v)
	}
}

func TestResyncOrders(t *testing.T) {
	const week, month = "2026-12-17T00:00:00", "2026-12-01T00:00:00"
	now := time.Date(2026, 12, 24, 4, 35, 0, 0, time.UTC)
	fail := true
	svc, spy, dates := salesService(t, func(date string) (int, string) {
		if date == month && fail {
			return 500, ""
		}
		return 200, salesBody
	})
	// The month fails: the week is saved, the month is read again the next night and only then no more.
	if err := svc.ResyncOrders(context.Background(), now); err == nil {
		t.Fatal("the failed month is not reported")
	}
	fail = false
	for range 2 {
		if err := svc.ResyncOrders(context.Background(), now); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{week, month, week, month, week}; !slices.Equal(*dates, want) {
		t.Fatalf("asked %v", *dates)
	}
	if want := []string{week, week, month, week}; !slices.Equal(spy.since, want) {
		t.Fatalf("saved %v", spy.since)
	}
	// Only the orders are saved.
	if v := spy.sales[0]; len(v.Orders) != 1 || v.Orders[0].Amount != "30005.06" || len(v.OrderItems) != 1 || v.OrderItems[0].Line != 1 || v.Receipts != nil {
		t.Fatalf("%+v", v)
	}
	// The beginning of a month is within the week.
	svc, _, dates = salesService(t, func(string) (int, string) { return 200, salesBody })
	if err := svc.ResyncOrders(context.Background(), time.Date(2027, 1, 8, 4, 35, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if want := []string{"2027-01-01T00:00:00"}; !slices.Equal(*dates, want) {
		t.Fatalf("asked %v", *dates)
	}
}

// By a part of a response the orders of the rest would be removed.
func TestResyncOrdersRefusesBrokenResponse(t *testing.T) {
	for i := range len(salesBody) {
		svc, spy, _ := salesService(t, func(string) (int, string) { return 200, salesBody[:i] })
		if i%7 != 0 && i < len(salesBody)-5 {
			continue
		}
		if err := svc.ResyncOrders(context.Background(), time.Date(2027, 1, 8, 4, 35, 0, 0, time.UTC)); err == nil || len(spy.since) != 0 {
			t.Fatalf("cut at %d: err %v, saved %v", i, err, spy.since)
		}
	}
	for _, body := range []string{`null`, `{}`, `{"data":null}`, `{"data":{"orders":[]}}`, `{"data":{"orders":null,"ordersItems":[]}}`, salesBody + `1`} {
		svc, spy, _ := salesService(t, func(string) (int, string) { return 200, body })
		if err := svc.ResyncOrders(context.Background(), time.Date(2027, 1, 8, 4, 35, 0, 0, time.UTC)); err == nil || len(spy.since) != 0 {
			t.Fatalf("%s: err %v, saved %v", fmt.Sprintf("%.40s", body), err, spy.since)
		}
	}
}
