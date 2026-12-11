package postgres

import (
	"context"
	"slices"
	"testing"
	"time"

	"rms/internal/domain/models"
)

// The receipts of goods polled from 1C make the task «Приёмка» of a store in the monitoring: the receipts shipped by
// now and not accepted before the day; done when all are accepted (a receipt that left the list of the store is
// accepted).
func TestGoodsReceiptsTask(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if now.Sub(today) < 10*time.Minute {
		t.Skip("too close to midnight: the moments of the test would fall on the day before")
	}
	const store, archived, closed = "00000000-0000-0000-0000-0000000000c1", "00000000-0000-0000-0000-0000000000c2", "00000000-0000-0000-0000-0000000000c3"
	if _, err := s.db.Exec(`INSERT INTO stores(id,code,name,address,status) VALUES($1,'10071','71_Приёмка','','on'),($2,'10072','72_Архив','','arch'),($3,'8072','ЯЯЯ_8072','','on')`, store, archived, closed); err != nil {
		t.Fatal(err)
	}
	ids, err := s.ReceiptStoreIDs(ctx)
	if err != nil || !slices.Contains(ids, store) || slices.Contains(ids, archived) || slices.Contains(ids, closed) {
		t.Fatalf("stores to poll: %v %v", ids, err)
	}
	day := func(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") + "T09:30:00" }
	receipt := func(id, status, created string) models.GoodsReceipt {
		return models.GoodsReceipt{Type: "RECEIPT", ID: id, Number: "N-" + id, Status: status, CreatedAt: created, Sender: "Склад", Amount: 100}
	}
	task := func() *models.StoreMonitorTask {
		t.Helper()
		m, err := s.StoreMonitor(ctx, "UTC", "today")
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range m.Stores {
			if v.StoreID != store {
				continue
			}
			for i := range v.Tasks {
				if v.Tasks[i].Service == models.ReceiptTaskService {
					return &v.Tasks[i]
				}
			}
		}
		return nil
	}
	if task() != nil {
		t.Fatal("a task without receipts")
	}
	t0, t1, t2 := now.Add(-3*time.Minute), now.Add(-2*time.Minute), now.Add(-time.Minute)
	// Shipped today, not shipped yet, accepted two days ago (first seen accepted: its own day), shipped three days ago and
	// still not accepted (carried over).
	if err := s.SaveGoodsReceipts(ctx, store, []models.GoodsReceipt{receipt("1", "shipped", day(0)), receipt("2", "NEW", day(0)), receipt("3", "ACCEPTED", day(-2)), receipt("4", "SHIPPED", day(-3)), receipt("1", "SHIPPED", day(0))}, t0); err != nil {
		t.Fatal(err)
	}
	v := task()
	if v == nil || v.Name != "Приёмка" || v.Status != "new" || *v.Total != 2 || *v.Pending != 2 || v.Start != t0.Format("15:04") {
		t.Fatalf("shipped: %+v", v)
	}
	// One accepted, one shipped, the one carried over left the list (accepted).
	if err := s.SaveGoodsReceipts(ctx, store, []models.GoodsReceipt{receipt("1", "ACCEPTED", day(0)), receipt("2", "SHIPPED", day(0)), receipt("3", "ACCEPTED", day(-2))}, t1); err != nil {
		t.Fatal(err)
	}
	if v = task(); v.Status != "in_progress" || *v.Total != 3 || *v.Pending != 1 {
		t.Fatalf("partly accepted: %+v", v)
	}
	if err := s.SaveGoodsReceipts(ctx, store, []models.GoodsReceipt{}, t2); err != nil {
		t.Fatal(err)
	}
	if v = task(); v.Status != "completed" || *v.Total != 3 || *v.Pending != 0 {
		t.Fatalf("accepted: %+v", v)
	}
	// The accepted receipts are kept for 60 days; a receipt not shipped that left the list is forgotten.
	if _, err := s.db.Exec(`INSERT INTO goods_receipts(type,id,store_id,shipped_at,accepted_at,seen_at) VALUES('RECEIPT','old',$1,$2::timestamp,$2::timestamp,$2::timestamp)`, store, today.AddDate(0, 0, -61).Format(time.DateTime)); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveGoodsReceipts(ctx, store, []models.GoodsReceipt{receipt("5", "NEW", day(0))}, now); err != nil {
		t.Fatal(err)
	}
	var left []string
	rows, err := s.db.Query(`SELECT id FROM goods_receipts WHERE store_id=$1 ORDER BY id`, store)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		left = append(left, id)
	}
	if !slices.Equal(left, []string{"1", "2", "3", "4", "5"}) {
		t.Fatalf("kept: %v", left)
	}
	if got := receiptTime("2026-12-09T10:21:05+10:00"); got != "2026-12-09 10:21:05" {
		t.Fatalf("receipt time: %q", got)
	}
	if got := receiptTime("2026-12-09"); got != "2026-12-09 00:00:00" {
		t.Fatalf("receipt date: %q", got)
	}
	if got := receiptTime("09.12.2026"); got != "" {
		t.Fatalf("not a date: %q", got)
	}
}

// «Приёмка» of a past day: a receipt accepted after the day is shown accepted (counted in Later), not pending; the
// task is done when all the receipts of the day are accepted by now.
func TestGoodsReceiptsTaskAcceptedLater(t *testing.T) {
	s := authTestStorage(t)
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if now.Sub(today) < 10*time.Minute {
		t.Skip("too close to midnight: the moments of the test would fall on the day before")
	}
	const store = "00000000-0000-0000-0000-0000000000c1"
	if _, err := s.db.Exec(`INSERT INTO stores(id,code,name,address,status) VALUES($1,'10071','71_Приёмка','','on')`, store); err != nil {
		t.Fatal(err)
	}
	at := func(days int, hour int) string { return today.AddDate(0, 0, days).Add(time.Duration(hour) * time.Hour).Format(time.DateTime) }
	// Shipped yesterday: accepted yesterday, accepted this morning, not accepted.
	if _, err := s.db.Exec(`INSERT INTO goods_receipts(type,id,store_id,shipped_at,accepted_at,seen_at) VALUES
 ('RECEIPT','y1',$1,$2::timestamp,$3::timestamp,$2::timestamp),('RECEIPT','y2',$1,$2::timestamp,$4::timestamp,$2::timestamp),('RECEIPT','y3',$1,$2::timestamp,NULL,$2::timestamp)`,
		store, at(-1, 9), at(-1, 15), today.Add(now.Sub(today)/2).Format(time.DateTime)); err != nil {
		t.Fatal(err)
	}
	task := func() models.StoreMonitorTask {
		t.Helper()
		m, err := s.StoreMonitor(context.Background(), "UTC", "yesterday")
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range m.Stores {
			for _, x := range v.Tasks {
				if v.StoreID == store && x.Service == models.ReceiptTaskService {
					return x
				}
			}
		}
		t.Fatal("no task")
		return models.StoreMonitorTask{}
	}
	if v := task(); v.Status != "in_progress" || *v.Total != 3 || *v.Pending != 1 || v.Later == nil || *v.Later != 1 {
		t.Fatalf("one accepted later, one not: %+v", v)
	}
	if _, err := s.db.Exec(`UPDATE goods_receipts SET accepted_at=$1::timestamp WHERE id='y3'`, today.Add(now.Sub(today)/2).Format(time.DateTime)); err != nil {
		t.Fatal(err)
	}
	if v := task(); v.Status != "completed" || *v.Total != 3 || *v.Pending != 0 || *v.Later != 2 {
		t.Fatalf("all accepted, two later: %+v", v)
	}
}
