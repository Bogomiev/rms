package goodsrequest

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type fake struct {
	kind    string
	decided bool
	asked   string
	saved   models.RequestSettings
}

func (f *fake) GoodsRequests(context.Context, int, string) ([]models.Markdown, error) {
	return nil, nil
}
func (f *fake) Markdown(_ context.Context, id int64, _ string) (models.Markdown, error) {
	return models.Markdown{ID: id, Kind: f.kind}, nil
}
func (f *fake) DecideGoodsRequest(context.Context, int64, bool, *int, string, int64, string) error {
	f.decided = true
	return nil
}
func (f *fake) CheckGoodsRequest(context.Context, int64, int64, string) error  { return nil }
func (f *fake) RevokeGoodsRequest(context.Context, int64, int64, string) error { return nil }
func (f *fake) StoreReturns(context.Context, int, string) ([]models.StoreReturn, error) {
	return nil, nil
}
func (f *fake) GoodsRequestStores(context.Context) ([]models.RequestStore, []models.RequestManager, error) {
	return nil, nil, nil
}
func (f *fake) SetStoreMerchandiser(_ context.Context, store string, _ *int64) error {
	f.asked = store
	return nil
}
func (f *fake) UserHasApp(_ context.Context, user int64, _ string) (bool, error) {
	return user == 7, nil
}
func (f *fake) GoodsRequestHistory(context.Context, int64) ([]models.RequestEvent, error) {
	return nil, nil
}
func (f *fake) HoldGoodsRequest(context.Context, int64, int64, string) error { return nil }
func (f *fake) SearchGoodsRequests(_ context.Context, id int64, document string, _ int, _ string) ([]models.Markdown, error) {
	f.asked = fmt.Sprintf("%d|%s", id, document)
	return nil, nil
}
func (f *fake) SearchStoreReturns(context.Context, string, int, string) ([]models.StoreReturn, error) {
	return nil, nil
}
func (f *fake) GoodsRequestSettings(context.Context, int64) (*models.RequestSettings, error) {
	return nil, nil
}
func (f *fake) SetGoodsRequestSettings(_ context.Context, _ int64, v models.RequestSettings) error {
	f.saved = v
	return nil
}
func (f *fake) StoreReturn(_ context.Context, id string, _ string) (models.StoreReturn, error) {
	f.asked = id
	return models.StoreReturn{ID: id}, nil
}

// A return request is asked by its id (normalized); another id is invalid.
func TestReturn(t *testing.T) {
	f := &fake{}
	s := New(f, "UTC")
	if _, err := s.Return(context.Background(), "x"); !errors.Is(err, services.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := s.Return(context.Background(), "6F9619FF-8B86-D011-B42D-00C04FC964FF"); err != nil || f.asked != "6f9619ff-8b86-d011-b42d-00c04fc964ff" {
		t.Fatal(err, f.asked)
	}
}

// A markdown is approved with a discount, a return or a write-off without one; a rejection needs a message and no
// discount.
func TestDecide(t *testing.T) {
	pct := func(v int) *int { return &v }
	for _, c := range []struct {
		name    string
		kind    string
		approve bool
		in      models.GoodsRequestDecision
		ok      bool
	}{
		{"markdown with a discount", models.RequestMarkdown, true, models.GoodsRequestDecision{Discount: pct(30)}, true},
		{"markdown without a discount", models.RequestMarkdown, true, models.GoodsRequestDecision{}, false},
		{"discount out of range", models.RequestMarkdown, true, models.GoodsRequestDecision{Discount: pct(100)}, false},
		{"return", models.RequestReturn, true, models.GoodsRequestDecision{Message: "Ок"}, true},
		{"return with a discount", models.RequestReturn, true, models.GoodsRequestDecision{Discount: pct(30)}, false},
		{"reject with a message", models.RequestWriteOff, false, models.GoodsRequestDecision{Message: " Нет фото "}, true},
		{"reject without a message", models.RequestWriteOff, false, models.GoodsRequestDecision{Message: " "}, false},
		{"reject with a discount", models.RequestMarkdown, false, models.GoodsRequestDecision{Message: "Нет", Discount: pct(30)}, false},
	} {
		f := &fake{kind: c.kind}
		_, err := New(f, "UTC").Decide(context.Background(), 1, c.approve, c.in, 7)
		if (err == nil) != c.ok || f.decided != c.ok || (!c.ok && !errors.Is(err, services.ErrInvalid)) {
			t.Fatalf("%s: %v decided=%v", c.name, err, f.decided)
		}
	}
}

// The period of a list: 30 days by default and at least, 90 at most.
func TestListPeriod(t *testing.T) {
	for in, want := range map[int]int{0: 30, -5: 30, 7: 30, 30: 30, 45: 45, 90: 90, 365: 90} {
		if got := listPeriod(in); got != want {
			t.Errorf("listPeriod(%d) = %d, want %d", in, got, want)
		}
	}
}

// A store is assigned to a user given the application or left not assigned; another user or a bad store is invalid.
func TestSetStoreMerchandiser(t *testing.T) {
	s := New(&fake{}, "Europe/Moscow")
	store := "3A029EF2-B047-11F1-95F7-00155D1A2B22"
	manager, other, zero := int64(7), int64(8), int64(0)
	if err := s.SetStoreMerchandiser(context.Background(), store, &manager); err != nil {
		t.Fatalf("assign: %v", err)
	}
	if f := s.storage.(*fake); f.asked != "3a029ef2-b047-11f1-95f7-00155d1a2b22" {
		t.Fatalf("store asked %q", f.asked)
	}
	if err := s.SetStoreMerchandiser(context.Background(), store, nil); err != nil {
		t.Fatalf("unassign: %v", err)
	}
	for _, c := range []struct {
		store string
		user  *int64
	}{{store, &other}, {store, &zero}, {"bad", &manager}, {"00000000-0000-0000-0000-000000000000", nil}} {
		if err := s.SetStoreMerchandiser(context.Background(), c.store, c.user); !errors.Is(err, services.ErrInvalid) {
			t.Errorf("%q: %v, want invalid", c.store, err)
		}
	}
}

// The office is told when a markdown nobody decided is approved automatically: 20 minutes after it was sent; not for the
// ones taken over by the office, the decided ones, the returns and the write-offs.
func TestWithAutoAt(t *testing.T) {
	at := "2026-12-22T23:50:00"
	list := withAutoAt([]models.Markdown{
		{Kind: "markdown", Status: "pending", StatusAt: at}, {Kind: "markdown", Status: "pending", StatusAt: at, Manual: true},
		{Kind: "return", Status: "pending", StatusAt: at}, {Kind: "markdown", Status: "approved", StatusAt: at},
	})
	for i, want := range []string{"2026-12-23T00:10:00", "", "", ""} {
		if list[i].AutoAt != want {
			t.Errorf("%d: %q, want %q", i, list[i].AutoAt, want)
		}
	}
}

// A number is searched as the number of a request and as a part of the number of a document without hyphens; a short
// text is not a document, nothing to search for asks nothing.
func TestSearch(t *testing.T) {
	for q, want := range map[string]string{" 4107 ": "4107|4107", "12": "12|", "ВП-000918": "0|вп000918", "ВП": "", "-5": "", "": ""} {
		f := &fake{}
		if v, err := New(f, "UTC").Search(context.Background(), q); err != nil || f.asked != want || v.Requests == nil && want == "" {
			t.Errorf("%q: asked %q, want %q (%v)", q, f.asked, want, err)
		}
	}
}

// The settings of a user: known stores and days only, the favourite stores once each.
func TestSetSettings(t *testing.T) {
	const store = "3a029ef2-b047-11f1-95f7-00155d1a2b22"
	f := &fake{}
	s := New(f, "UTC")
	if err := s.SetSettings(context.Background(), 7, models.RequestSettings{Scope: "m12", Depth: 7, ShowDone: true, Favorites: []string{store, "3A029EF2-B047-11F1-95F7-00155D1A2B22"}}); err != nil {
		t.Fatal(err)
	}
	if want := (models.RequestSettings{Scope: "m12", Depth: 7, ShowDone: true, Favorites: []string{store}}); !reflect.DeepEqual(f.saved, want) {
		t.Fatalf("saved %+v", f.saved)
	}
	for _, in := range []models.RequestSettings{{Scope: "x", Depth: 3}, {Scope: "m0", Depth: 3}, {Scope: "my", Depth: 5}, {Depth: 3, Favorites: []string{"bad"}}} {
		if err := s.SetSettings(context.Background(), 7, in); !errors.Is(err, services.ErrInvalid) {
			t.Errorf("%+v: %v, want invalid", in, err)
		}
	}
}
