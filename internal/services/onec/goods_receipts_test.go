package onec

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rms/internal/domain/models"
)

type receiptRepo struct {
	stores []string
	saved  map[string][]models.GoodsReceipt
}

func (r *receiptRepo) ReceiptStoreIDs(context.Context) ([]string, error) { return r.stores, nil }
func (r *receiptRepo) SaveGoodsReceipts(_ context.Context, store string, items []models.GoodsReceipt, _ time.Time) error {
	r.saved[store] = items
	return nil
}

// The receipts are read store by store, all the pages; a store that fails stops the run (1C is not asked further).
func TestSyncGoodsReceipts(t *testing.T) {
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/GetGoodsReceipts" {
			t.Errorf("unexpected request: %s", r.URL)
		}
		store, page := r.URL.Query().Get("store"), r.URL.Query().Get("page")
		asked = append(asked, store+":"+page)
		switch {
		case store == "s1" && page == "":
			w.Write([]byte(`{"page":1,"totalPages":2,"items":[{"type":"RECEIPT","id":"a","number":"1","status":"SHIPPED","created_at":"2026-12-09T10:00:00","sender":"Склад","amount":10}]}`))
		case store == "s1" && page == "2":
			w.Write([]byte(`{"page":2,"totalPages":2,"items":[{"type":"TRANSFER","id":"b","status":"ACCEPTED"}]}`))
		case store == "s2":
			w.Write([]byte(`{"page":1,"totalPages":1}`))
		default:
			w.Write([]byte(`{"page":1,"totalPages":1,"items":[]}`))
		}
	}))
	defer server.Close()
	svc, err := New(Config{BaseURL: server.URL, Timeout: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	repo := &receiptRepo{stores: []string{"s1", "s2", "s3"}, saved: map[string][]models.GoodsReceipt{}}
	svc.ConfigureReceipts(repo)
	err = svc.SyncGoodsReceipts(context.Background(), time.Now)
	if err == nil || !strings.Contains(err.Error(), "items array") || !strings.Contains(err.Error(), "2 of 3") {
		t.Fatalf("a response without items: %v", err)
	}
	if got := repo.saved["s1"]; len(got) != 2 || got[0].ID != "a" || got[1].Type != "TRANSFER" {
		t.Fatalf("store 1: %+v", got)
	}
	if _, ok := repo.saved["s2"]; ok || strings.Join(asked, ",") != "s1:,s1:2,s2:" {
		t.Fatalf("asked %v, saved %v", asked, repo.saved)
	}
}
