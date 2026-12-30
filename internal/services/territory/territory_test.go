package territory

import (
	"context"
	"errors"
	"testing"
	"time"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type stub struct {
	events    []models.SellerEvent
	activity  []models.SellerEvent
	favorites []string
	blocked   bool
}

func (s *stub) EnsureSeller(context.Context, models.OneCSeller, string, string) (bool, error) {
	return s.blocked, nil
}

func (s *stub) AddSellerActivity(_ context.Context, in models.SellerEvent, _ string) error {
	s.activity = append(s.activity, in)
	return nil
}

func (s *stub) AddSellerEvent(_ context.Context, in models.SellerEvent, _ int64, _ string) error {
	s.events = append(s.events, in)
	return nil
}
func (s *stub) FavoriteStores(context.Context, int64) ([]string, error) { return s.favorites, nil }
func (s *stub) SetFavoriteStores(_ context.Context, _ int64, v []string) error {
	s.favorites = v
	return nil
}

const store = "018e166f-4220-11f1-95f7-00155d1a2b22"

func TestSellerEvents(t *testing.T) {
	st := &stub{}
	s := New(st, "UTC")
	ctx := context.Background()
	if err := s.SellerEvent(ctx, models.SellerEvent{StoreID: store, SellerID: " 42 ", SellerName: " Ольга Петрова ", Kind: "in"}, 7); err != nil || st.events[0].SellerID != "42" || st.events[0].SellerName != "Ольга Петрова" {
		t.Fatalf("in: %v %+v", err, st.events)
	}
	for _, in := range []models.SellerEvent{
		{StoreID: "x", SellerID: "1", Kind: "in"},
		{StoreID: store, SellerID: " ", Kind: "in"},
		{StoreID: store, SellerID: "1", Kind: "break"},
	} {
		if err := s.SellerEvent(ctx, in, 7); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%+v: %v", in, err)
		}
	}
	if err := s.SellerEvent(ctx, models.SellerEvent{StoreID: store, SellerID: "1", Kind: "out"}, 0); !errors.Is(err, services.ErrInvalid) {
		t.Fatal("no user")
	}
	// A blocked seller does not come in and does not act, but goes out.
	st.blocked = true
	blocked := models.SellerEvent{StoreID: store, SellerID: "42", Kind: "in"}
	if err := s.SellerEvent(ctx, blocked, 7); !errors.Is(err, services.ErrForbidden) {
		t.Fatalf("blocked in: %v", err)
	}
	if err := s.SellerActivity(ctx, blocked); !errors.Is(err, services.ErrForbidden) {
		t.Fatalf("blocked activity: %v", err)
	}
	blocked.Kind = "out"
	if err := s.SellerEvent(ctx, blocked, 7); err != nil {
		t.Fatalf("blocked out: %v", err)
	}
	st.blocked = false
	// The time of a seller chosen before: up to 17 hours back, not in the future.
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	for at, ok := range map[time.Time]bool{now.Add(-3 * time.Hour): true, now.Add(-18 * time.Hour): false, now.Add(time.Hour): false} {
		at := at
		err := s.SellerEvent(ctx, models.SellerEvent{StoreID: store, SellerID: "1", Kind: "in", At: &at}, 7)
		if ok != (err == nil) {
			t.Fatalf("%v: %v", at, err)
		}
	}
}

func TestFavorites(t *testing.T) {
	st := &stub{}
	s := New(st, "UTC")
	ctx := context.Background()
	if err := s.SetFavorites(ctx, 7, models.FavoriteStores{Stores: []string{store}}); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Favorites(ctx, 7); err != nil || len(v.Stores) != 1 {
		t.Fatalf("%+v %v", v, err)
	}
	if err := s.SetFavorites(ctx, 7, models.FavoriteStores{Stores: []string{"not a store"}}); !errors.Is(err, services.ErrInvalid) {
		t.Fatal("bad id")
	}
}

// The activity of a seller: a known store and a seller, the time up to 17 hours back; the kind is not used.
func TestSellerActivity(t *testing.T) {
	st := &stub{}
	s := New(st, "UTC")
	ctx := context.Background()
	if err := s.SellerActivity(ctx, models.SellerEvent{StoreID: store, SellerID: " 42 ", SellerName: " Ольга "}); err != nil || st.activity[0].SellerID != "42" || st.activity[0].SellerName != "Ольга" {
		t.Fatalf("activity: %v %+v", err, st.activity)
	}
	for _, in := range []models.SellerEvent{{StoreID: "x", SellerID: "1"}, {StoreID: store, SellerID: " "}} {
		if err := s.SellerActivity(ctx, in); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%+v: %v", in, err)
		}
	}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	late := now.Add(-18 * time.Hour)
	if err := s.SellerActivity(ctx, models.SellerEvent{StoreID: store, SellerID: "1", At: &late}); !errors.Is(err, services.ErrInvalid) {
		t.Fatalf("too old: %v", err)
	}
}
