package shelflife

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type stub struct{ Storage }

func (stub) SetShelfLifeItem(context.Context, int64, uuid.UUID, []models.ShelfLifeLot, int64, string) (string, error) {
	return "in_progress", nil
}
func (stub) SetShelfLifeSettings(context.Context, models.ShelfLifeSettings) error { return nil }
func (stub) SetShelfLifeRule(context.Context, bool, uuid.UUID, models.ShelfLifeRuleInput, int64) error {
	return nil
}
func (stub) SetShelfLifeRules(context.Context, models.ShelfLifeRulesInput, int64) error { return nil }
func (stub) SaveMarkdownScheme(_ context.Context, v models.MarkdownScheme) (models.MarkdownScheme, error) {
	return v, nil
}

func n(v int) *int { return &v }

func TestValidSteps(t *testing.T) {
	for _, tc := range []struct {
		steps []models.MarkdownStep
		ok    bool
	}{
		{[]models.MarkdownStep{{Percent: 20}}, true},
		{[]models.MarkdownStep{{Percent: 15}, {Days: n(14), Percent: 25}, {Days: n(7), Percent: 40}}, true},
		{nil, false},
		{[]models.MarkdownStep{{Days: n(3), Percent: 20}}, false},
		{[]models.MarkdownStep{{Percent: 30}, {Days: n(5), Percent: 20}}, false},
		{[]models.MarkdownStep{{Percent: 10}, {Days: n(5), Percent: 20}, {Days: n(7), Percent: 30}}, false},
		{[]models.MarkdownStep{{Percent: 100}}, false},
	} {
		if validSteps(tc.steps) != tc.ok {
			t.Errorf("%+v: want %v", tc.steps, tc.ok)
		}
	}
}

func TestValidRule(t *testing.T) {
	for _, tc := range []struct {
		rule models.ShelfLifeRule
		ok   bool
	}{
		{models.ShelfLifeRule{}, true},
		{models.ShelfLifeRule{Accept: &models.ShelfLifeAccept{Mode: "pct", Value: 70}, Task: &models.ShelfLifeTaskRule{Mode: "left", Days: 14}, Return: &models.ShelfLifeReturn{Mode: "none"},
			Markdown: &models.ShelfLifeMarkdown{Mode: "auto", Scheme: 3, Days: 5}, Writeoff: &models.ShelfLifeWriteoff{Utilization: "hand", Result: "office", Compensation: 50}}, true},
		{models.ShelfLifeRule{Accept: &models.ShelfLifeAccept{Mode: "pct", Value: 120}}, false},
		{models.ShelfLifeRule{Task: &models.ShelfLifeTaskRule{Mode: "left"}}, false},
		{models.ShelfLifeRule{Task: &models.ShelfLifeTaskRule{Mode: "always", Days: 3}}, false},
		{models.ShelfLifeRule{Return: &models.ShelfLifeReturn{Mode: "maybe"}}, false},
		{models.ShelfLifeRule{Markdown: &models.ShelfLifeMarkdown{Mode: "approve", Days: 3}}, true},
		{models.ShelfLifeRule{Markdown: &models.ShelfLifeMarkdown{Mode: "auto", Days: 5, Rule: 2}, Writeoff: &models.ShelfLifeWriteoff{Utilization: "store", Result: "store", Mode: "auto", Rule: 3}}, true},
		{models.ShelfLifeRule{Markdown: &models.ShelfLifeMarkdown{Mode: "approve", Scheme: -1, Days: 3}}, false},
		{models.ShelfLifeRule{Return: &models.ShelfLifeReturn{Mode: "approve", Days: 5, Rule: 2}}, false},
		{models.ShelfLifeRule{Writeoff: &models.ShelfLifeWriteoff{Utilization: "store", Result: "store", Mode: "none"}}, false},
		{models.ShelfLifeRule{Writeoff: &models.ShelfLifeWriteoff{Utilization: "store", Result: "store", Compensation: 101}}, false},
	} {
		if validRule(tc.rule) != tc.ok {
			t.Errorf("%+v: want %v", tc.rule, tc.ok)
		}
	}
}

func TestInput(t *testing.T) {
	s := New(stub{}, "UTC")
	ctx := context.Background()
	product := uuid.New()
	id := int64(4)
	for _, lots := range [][]models.ShelfLifeLot{
		{{Produced: "2099-01-01", Quantity: 1}},
		{{Produced: "2026-01-01", Quantity: 1}, {Produced: "2026-01-01", Quantity: 2}},
		{{Produced: "2026-01-01", Quantity: -1}},
		{{Produced: "2026-01-01", Quantity: 1.0001}},
		{{Produced: "2026-01-01", Quantity: 1, Action: "sell"}},
		{{Produced: "2026-01-01", Quantity: 1, MarkdownID: &id}},
		{{Produced: "01.01.2026", Quantity: 1}},
	} {
		if _, err := s.SetItem(ctx, 1, product, models.ShelfLifeItemInput{Lots: lots}, 1); !errors.Is(err, services.ErrInvalid) {
			t.Errorf("%+v: %v", lots, err)
		}
	}
	if v, err := s.SetItem(ctx, 1, product, models.ShelfLifeItemInput{Lots: []models.ShelfLifeLot{{Produced: "2026-01-01", Quantity: 0}, {Produced: "2026-01-02", Quantity: 1.5, Action: "writeoff", MarkdownID: &id}}}, 1); err != nil || v != "in_progress" {
		t.Fatal(v, err)
	}
	if err := s.SetRule(ctx, true, uuid.New(), models.ShelfLifeRuleInput{ShelfLife: n(30)}, 1); !errors.Is(err, services.ErrInvalid) {
		t.Error("shelf life of a group:", err)
	}
	if err := s.SetRule(ctx, false, uuid.New(), models.ShelfLifeRuleInput{ShelfLife: n(30)}, 1); err != nil {
		t.Error(err)
	}
	accept := models.ShelfLifeRule{Accept: &models.ShelfLifeAccept{Mode: "pct", Value: 70}}
	for name, in := range map[string]models.ShelfLifeRulesInput{
		"nothing":        {Products: []uuid.UUID{product}},
		"no products":    {Set: accept},
		"twice":          {Products: []uuid.UUID{product, product}, Set: accept},
		"unknown part":   {Products: []uuid.UUID{product}, Clear: []string{"price"}},
		"set and clear":  {Products: []uuid.UUID{product}, Set: accept, Clear: []string{"accept"}},
		"a part invalid": {Products: []uuid.UUID{product}, Set: models.ShelfLifeRule{Accept: &models.ShelfLifeAccept{Mode: "pct", Value: 700}}},
	} {
		if err := s.SetRules(ctx, in, 1); !errors.Is(err, services.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := s.SetRules(ctx, models.ShelfLifeRulesInput{Products: []uuid.UUID{product, uuid.New()}, Set: accept, Clear: []string{"task"}}, 1); err != nil {
		t.Error(err)
	}
	classes := []models.ShelfLifeClass{{Name: "А", Days: n(5), On: true}, {Name: "Б", Days: n(15)}, {Name: "В", Days: n(60)}, {Name: "Г", Days: n(180)}, {Name: "Д"}}
	if err := s.SetSettings(ctx, models.ShelfLifeSettings{Classes: classes, TaskDue: "12:00"}); err != nil {
		t.Error(err)
	}
	classes[2].Days = n(10)
	if err := s.SetSettings(ctx, models.ShelfLifeSettings{Classes: classes, TaskDue: "12:00"}); !errors.Is(err, services.ErrInvalid) {
		t.Error("days not growing:", err)
	}
	if err := s.SetSettings(ctx, models.ShelfLifeSettings{Classes: classes[:4], TaskDue: "25:00"}); !errors.Is(err, services.ErrInvalid) {
		t.Error("bad settings:", err)
	}
}
