package handler

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"reflect"
	"rms/internal/domain/models"
	"strings"
	"testing"
)

type catalogStub struct {
	serviceStub
	StoreService
	valid    bool
	err      error
	received string
}

func (s *catalogStub) UserTokenValid(_ context.Context, value string) (bool, error) {
	s.received = value
	return s.valid, s.err
}
func (s *catalogStub) SearchProducts(context.Context, models.ProductFilter) ([]models.Product, error) {
	return []models.Product{{ID: uuid.MustParse("00000000-0000-0000-0000-000000000001"), Code: "001", Name: "Product", MarkingType: "none", Images: []models.ProductImage{{URL: "https://example.org/image.jpg", Hash: "abc"}}, Barcodes: []models.BarcodeInfo{{Barcode: "123", Unit: "pc", Ratio: 1, IsBase: true}}}}, s.err
}
func (s *catalogStub) SearchProductHierarchy(_ context.Context, id *uuid.UUID) ([]models.ProductHierarchy, error) {
	group := models.ProductHierarchy{
		ID:   uuid.MustParse("00000000-0000-0000-0000-000000000001"),
		Code: "001", Name: "Group", Level: 1, Marked: true,
	}
	if id != nil && *id != group.ID {
		return []models.ProductHierarchy{}, s.err
	}
	return []models.ProductHierarchy{group}, s.err
}

func TestProductHierarchy(t *testing.T) {
	s := &catalogStub{}
	h := NewHandler(nil, s)
	h.Configure(s, s, 0, 0)
	const group = `[{"id":"00000000-0000-0000-0000-000000000001","code":"001","name":"Group","parent_id":"00000000-0000-0000-0000-000000000000","level":1,"marked":true}]`
	for _, tc := range []struct {
		query  string
		status int
		want   string
	}{
		{"", http.StatusOK, group},
		{"?id=00000000-0000-0000-0000-000000000001", http.StatusOK, group},
		{"?id=00000000-0000-0000-0000-000000000002", http.StatusOK, "[]"},
		{"?id=invalid", http.StatusBadRequest, ""},
	} {
		w := httptest.NewRecorder()
		h.ProductHierarchy(w, httptest.NewRequest(http.MethodGet, "/product_hierarchy"+tc.query, nil))
		if w.Code != tc.status {
			t.Fatalf("%q: got status %d, want %d", tc.query, w.Code, tc.status)
		}
		if tc.want == "" {
			continue
		}
		var got, want any
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%q: got %s, want %s", tc.query, w.Body, tc.want)
		}
	}
}

func (s *catalogStub) Stores(context.Context) (models.StoresResponse, error) {
	return models.StoresResponse{Page: 1, PerPage: 1, TotalPages: 1, TotalItems: 1, Items: []models.Store{{ID: uuid.MustParse("00000000-0000-0000-0000-000000000002"), Code: "001", Name: "Store", Address: "address"}}}, s.err
}
func TestCatalogResponses(t *testing.T) {
	s := &catalogStub{}
	h := NewHandler(nil, s)
	h.Configure(s, s, 0, 0)
	for _, tc := range []struct{ route, want string }{
		{"products", `[{"uid":"00000000-0000-0000-0000-000000000001","parent_id":"00000000-0000-0000-0000-000000000000","marked":false,"code":"001","name":"Product","markingType":"none","isWeight":false,"isThermalMode":false,"images":[{"url":"https://example.org/image.jpg","hash":"abc"}],"barcodes":[{"barcode":"123","unit":"pc","ratio":1,"isBase":true}]}]`},
		{"stores", `{"page":1,"perPage":1,"totalPages":1,"totalItems":1,"items":[{"id":"00000000-0000-0000-0000-000000000002","code":"001","name":"Store","uid_1c":"00000000-0000-0000-0000-000000000002","address":"address","price_type_promo":"00000000-0000-0000-0000-000000000000"}]}`},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/"+tc.route, nil)
		if tc.route == "products" {
			h.Products(w, r)
		} else {
			h.Stores(w, r)
		}
		if tc.route == "products" {
			body := w.Body.String()
			if strings.Index(body, `"images":`) <= strings.Index(body, `"barcodes":`) {
				t.Fatalf("images must follow barcodes: %s", body)
			}
		}
		var got, want any
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		json.Unmarshal([]byte(tc.want), &want)
		g, _ := json.Marshal(got)
		e, _ := json.Marshal(want)
		if w.Code != 200 || string(g) != string(e) {
			t.Fatal(w.Code, string(g))
		}
	}
}
func TestUserTokenValidStatus(t *testing.T) {
	for _, tc := range []struct {
		valid  bool
		err    error
		status int
	}{{true, nil, 200}, {false, nil, 400}, {false, errors.New("database"), 500}} {
		s := &catalogStub{valid: tc.valid, err: tc.err}
		h := NewHandler(nil, s)
		w := httptest.NewRecorder()
		h.UserTokenValid(w, httptest.NewRequest("GET", "/usertokenvalid?token=5f133fe4-7403-4741-9cb8-5da588fe83fd", nil))
		if w.Code != tc.status || s.received != "5f133fe4-7403-4741-9cb8-5da588fe83fd" {
			t.Fatal(w.Code, s.received)
		}
	}
}

func (s *catalogStub) StoreSelectionSettings(context.Context, string) (models.StoreSelectionSettings, error) {
	return models.StoreSelectionSettings{SellerSelectionAvailable: true, StoreSelectionAvailable: true, StoreSelectionRequired: true}, s.err
}

func TestUserTokenValidReturnsStoreSettings(t *testing.T) {
	h := NewHandler(nil, &catalogStub{valid: true})
	w := httptest.NewRecorder()
	h.UserTokenValid(w, httptest.NewRequest("GET", "/usertokenvalid?token=employee", nil))
	var settings models.StoreSelectionSettings
	if err := json.Unmarshal(w.Body.Bytes(), &settings); err != nil || w.Code != 200 || !settings.SellerSelectionAvailable || !settings.StoreSelectionAvailable || !settings.StoreSelectionRequired {
		t.Fatalf("unexpected settings: %s", w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("login settings must not be cached")
	}
}
