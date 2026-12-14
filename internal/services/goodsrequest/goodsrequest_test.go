package goodsrequest

import (
	"context"
	"errors"
	"testing"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type fake struct {
	kind    string
	decided bool
	asked   string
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
