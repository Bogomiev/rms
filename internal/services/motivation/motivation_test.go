package motivation

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type fake struct {
	Storage
	actions map[int64]models.MotivationAction
	saved   *models.MotivationAction
	mine    []string
}

func (f *fake) MotivationAction(_ context.Context, id int64) (models.MotivationAction, error) {
	a, ok := f.actions[id]
	if !ok {
		return a, services.ErrNotFound
	}
	return a, nil
}
func (f *fake) SaveMotivation(_ context.Context, a *models.MotivationAction, publish bool, _ int64) error {
	if a.ID == 0 {
		a.ID = 99
	}
	if publish {
		a.PublishedAt = "2026-12-18T10:00:00"
	}
	f.saved = a
	f.actions[a.ID] = *a
	return nil
}
func (f *fake) MotivationStoreExists(context.Context, string) (bool, error) { return true, nil }
func (f *fake) MotivationStoreActions(context.Context, string) ([]models.MotivationAction, error) {
	out := []models.MotivationAction{}
	for id := int64(1); id <= 10; id++ {
		if a, ok := f.actions[id]; ok {
			out = append(out, a)
		}
	}
	return out, nil
}
func (f *fake) MotivationMine(_ context.Context, _, from, to, seller string, _ []models.MotivationItem, key string) (models.MotivationMine, error) {
	f.mine = append(f.mine, from+".."+to+" "+seller+" "+key)
	return models.MotivationMine{Sum: 18400.4, Earn: 619.6}, nil
}

var store1, store2 = uuid.NewString(), uuid.NewString()

func day(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format(time.DateOnly) }

func full() models.MotivationAction {
	return models.MotivationAction{Name: " Икра ", From: day(-5), To: day(10), Stores: []string{store1},
		Items:   []models.MotivationItem{{ProductID: uuid.NewString(), Unit: "pc", Pay: map[string]float64{"_": 30}}},
		Widget:  models.MotivationWidget{From: day(-5), To: day(10), Show: models.MotivationShow{Name: true, My: true}},
		Results: models.MotivationResults{From: day(11), To: day(18)}}
}

func TestSaveRules(t *testing.T) {
	f := &fake{actions: map[int64]models.MotivationAction{}}
	s := New(f, "UTC")
	ctx := context.Background()
	// A draft takes a name and a period only.
	if _, err := s.Save(ctx, 0, models.MotivationSave{Action: models.MotivationAction{Name: "Черновик", From: day(1), To: day(3)}}, 1); err != nil {
		t.Fatal(err)
	}
	if f.saved.Widget.Details != "list" || f.saved.Results.Mode != "template" || f.saved.Results.Template != "podium" || f.saved.Results.Scope != "all" {
		t.Fatalf("defaults: %+v", f.saved)
	}
	// Published — everything.
	broken := map[string]func(*models.MotivationAction){
		"no stores":      func(a *models.MotivationAction) { a.Stores = nil },
		"no products":    func(a *models.MotivationAction) { a.Items = nil },
		"no pay":         func(a *models.MotivationAction) { a.Items[0].Pay = map[string]float64{} },
		"percent > 50":   func(a *models.MotivationAction) { a.Items[0].Unit, a.Items[0].Pay["_"] = "pct", 60 },
		"widget off":     func(a *models.MotivationAction) { a.Widget.From, a.Widget.To = day(20), day(25) },
		"nothing shown":  func(a *models.MotivationAction) { a.Widget.Show = models.MotivationShow{} },
		"no file":        func(a *models.MotivationAction) { a.Widget.Details = "file" },
		"results early":  func(a *models.MotivationAction) { a.Results.From = day(-6) },
		"over":           func(a *models.MotivationAction) { a.From, a.To = day(-9), day(-1) },
		"group twice":    func(a *models.MotivationAction) { a.Stores = []string{store1, store1} },
		"bad color":      func(a *models.MotivationAction) { a.Widget.Background = "red" },
		"unknown key":    func(a *models.MotivationAction) { a.Items[0].Pay["g1"] = 5 },
		"stores and all": func(a *models.MotivationAction) { a.All = true },
	}
	for name, change := range broken {
		a := full()
		change(&a)
		if _, err := s.Save(ctx, 0, models.MotivationSave{Action: a, Publish: true}, 1); !errors.Is(err, services.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Groups: the pay of every group; a store in one group.
	a := full()
	a.Stores = nil
	a.Groups = []models.MotivationGroup{{ID: "g1", Name: "Москва", Stores: []string{store1}}, {ID: "g2", Name: "Область", Stores: []string{store2}}}
	a.Items[0].Pay = map[string]float64{"g1": 30}
	if _, err := s.Save(ctx, 0, models.MotivationSave{Action: a, Publish: true}, 1); !errors.Is(err, services.ErrInvalid) {
		t.Fatalf("pay of one group: %v", err)
	}
	a.Items[0].Pay["g2"] = 40.555
	v, err := s.Save(ctx, 0, models.MotivationSave{Action: a, Publish: true}, 1)
	if err != nil || v.Name != "Икра" || v.Status != "active" || f.saved.Items[0].Pay["g2"] != 40.56 {
		t.Fatalf("groups: %+v %v", v, err)
	}
	// Started: the start stays; ended: only the results change.
	moved := v
	moved.From = day(-4)
	if _, err = s.Save(ctx, v.ID, models.MotivationSave{Action: moved}, 1); !errors.Is(err, services.ErrInvalid) {
		t.Fatalf("moved start: %v", err)
	}
	over := v
	over.From, over.To = day(-20), day(-2)
	f.actions[v.ID] = over
	if _, err = s.Save(ctx, v.ID, models.MotivationSave{Action: over}, 1); !errors.Is(err, services.ErrConflict) {
		t.Fatalf("ended: %v", err)
	}
}

func TestStoreCards(t *testing.T) {
	pub := "2026-01-01T00:00:00"
	product := uuid.NewString()
	running := full()
	running.ID, running.PublishedAt, running.Name = 1, pub, "Икра"
	running.Groups, running.Stores = []models.MotivationGroup{{ID: "g1", Name: "Москва", Stores: []string{store1}}}, nil
	running.Items = []models.MotivationItem{{ProductID: product, Code: "10112", Name: "Икра горбуши", Unit: "pc", Pay: map[string]float64{"g1": 30}}, {ProductID: uuid.NewString(), Unit: "pc", Pay: map[string]float64{}}}
	announced := full()
	announced.ID, announced.PublishedAt, announced.From, announced.To, announced.All, announced.Stores = 2, pub, day(3), day(9), true, nil
	announced.Widget.From, announced.Widget.Name = day(-1), "Скоро"
	ended := full()
	ended.ID, ended.PublishedAt, ended.From, ended.To = 3, pub, day(-20), day(-2)
	ended.Widget.To = day(-2)
	ended.Results = models.MotivationResults{From: day(-1), To: day(5), Mode: "template", Scope: "all", Data: map[string]models.MotivationResultData{"_": {Rows: []models.MotivationResultRow{
		{Seller: "Б", Earn: 100}, {Seller: "А", Earn: 300}, {Seller: "В", Earn: 100, Sum: 900}}}}}
	noResults := ended
	noResults.ID, noResults.Results.Data = 4, nil
	otherStore := full()
	otherStore.ID, otherStore.PublishedAt, otherStore.Stores = 5, pub, []string{store2}
	f := &fake{actions: map[int64]models.MotivationAction{1: running, 2: announced, 3: ended, 4: noResults, 5: otherStore}}
	v, err := New(f, "UTC").Store(context.Background(), store1, " Соколов А.В. ")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Cards) != 3 {
		t.Fatalf("cards: %+v", v.Cards)
	}
	c := v.Cards[0]
	if c.State != "run" || c.Group != "Москва" || len(c.Items) != 1 || c.Items[0].Pay != 30 || c.Mine == nil || c.Mine.Sum != 18400 || c.Mine.Earn != 620 {
		t.Fatalf("running: %+v", c)
	}
	if len(f.mine) != 2 || f.mine[0] != running.From+".."+day(0)+" Соколов А.В. g1" || f.mine[1] != ended.From+".."+ended.To+" Соколов А.В. _" {
		t.Fatalf("mine asked: %v", f.mine)
	}
	if c = v.Cards[1]; c.State != "run" || c.Name != "Скоро" || c.Mine != nil {
		t.Fatalf("announced: %+v", c)
	}
	if c = v.Cards[2]; c.State != "results" || c.Results == nil || c.Results.Rows[0].Seller != "А" || c.Results.Rows[1].Seller != "В" {
		t.Fatalf("ended: %+v", c)
	}
}

func TestFileType(t *testing.T) {
	for _, tc := range []struct{ name, content, want string }{
		{"a.png", "\x89PNG\r\n\x1a\n0000", "image/png"},
		{"a.pdf", "%PDF-1.7 ...", "application/pdf"},
		{"итоги.html", "<!DOCTYPE html><p>x</p>", "text/html"},
		{"итоги.htm", "plain words", "text/html"},
		{"a.txt", "plain words", ""},
		{"a.exe", "MZ\x90\x00", ""},
	} {
		if got := FileType(tc.name, []byte(tc.content)); got != tc.want {
			t.Errorf("%s: %q", tc.name, got)
		}
	}
}
