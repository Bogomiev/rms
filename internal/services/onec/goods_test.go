package onec

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestGetGoods(t *testing.T) {
	const parent = "b3fa4dd8-42f6-11e8-9e3b-001dd8b89db0"
	const child = "fb764dd7-c1e6-11eb-80ed-0cc47ae051d5"
	const body = `{
  "items":[
   {"uid":"08f3a5ee-f574-11ed-8112-0cc47ae051d5","parent_id":"` + parent + `","marked":true,
    "barcodes":[{"barcode":"2003960846259","unit":"шт","ratio":5}],"images":[],"receipts":[]},
   {"uid":"cf802a3e-c1e6-11eb-80ed-0cc47ae051d5","parent_id":""}
  ],
  "hierarchy":[
   {"uid":"` + parent + `","parent_id":"00000000-0000-0000-0000-000000000000","level":0,"marked":true},
   {"uid":"` + child + `","parent_id":"` + parent + `","code":"ЦБ-00000528","name":"Волшебное дерево","level":7}
  ]
 }`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/GetGoods" || r.URL.RawQuery != "" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		w.Write([]byte(body))
	}))
	defer server.Close()
	svc, err := New(Config{BaseURL: server.URL, Timeout: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.GetGoods(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p := uuid.MustParse(parent)
	if len(got.Items) != 2 || got.Items[0].ParentID != p || !got.Items[0].Marked ||
		len(got.Items[0].Barcodes) != 1 || got.Items[1].ParentID != uuid.Nil {
		t.Fatalf("unexpected items: %+v", got.Items)
	}
	if len(got.Hierarchy) != 2 || got.Hierarchy[0].ID != p || got.Hierarchy[0].ParentID != uuid.Nil ||
		!got.Hierarchy[0].Marked || got.Hierarchy[0].Level != 0 || got.Hierarchy[1].ID != uuid.MustParse(child) || got.Hierarchy[1].ParentID != p || got.Hierarchy[1].Level != 7 {
		t.Fatalf("unexpected hierarchy: %+v", got.Hierarchy)
	}
}

func TestGetGoodsInvalidResponse(t *testing.T) {
	for _, body := range []string{
		`null`, `{}`, `[]`, `{"items":[]}`,
		`{"items":[],"hierarchy":[]} {}`,
		`{"items":[{}],"hierarchy":[]}`,
		`{"items":[{"uid":"invalid"}],"hierarchy":[]}`,
		`{"items":[{"uid":"cc3dc5bd-6120-11ef-8da0-00155d1a6906"},{"uid":"cc3dc5bd-6120-11ef-8da0-00155d1a6906"}],"hierarchy":[]}`,
		`{"items":[],"hierarchy":[{"uid":"","code":"group","level":1}]}`,
		`{"items":[],"hierarchy":[{"uid":"fb764dd7-c1e6-11eb-80ed-0cc47ae051d5","level":1},{"uid":"fb764dd7-c1e6-11eb-80ed-0cc47ae051d5","level":1}]}`,
	} {
		t.Run(body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
			defer server.Close()
			svc, err := New(Config{BaseURL: server.URL, Timeout: time.Second}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.GetGoods(context.Background()); err == nil {
				t.Fatal("expected invalid response error")
			}
		})
	}
}
