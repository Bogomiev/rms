package requestrule

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type fake struct {
	Storage
	on       bool
	rules    []models.RequestRule
	facts    []models.RequestFacts
	reasons  []models.RequestReason
	legacy   []any
	approved map[int64]string
	judged   []int64
	saved    int
}

func (f *fake) RequestRules(context.Context, string) (models.RequestRules, error) {
	return models.RequestRules{On: f.on, Rules: f.rules}, nil
}
func (f *fake) RequestRulesOn(context.Context) (bool, error) { return f.on, nil }
func (f *fake) RequestReasons(context.Context, string) ([]models.RequestReason, error) {
	return f.reasons, nil
}
func (f *fake) RequestFacts(context.Context, []int64, string, string) ([]models.RequestFacts, error) {
	return f.facts, nil
}
func (f *fake) ApproveByRule(_ context.Context, id int64, r models.RequestRule, _ string) (bool, error) {
	f.approved[id] = r.Code
	return true, nil
}
func (f *fake) JudgeRequests(_ context.Context, ids []int64, _ string) error {
	f.judged = append(f.judged, ids...)
	return nil
}
func (f *fake) ApproveDueMarkdowns(_ context.Context, after time.Duration, discount int, tz string) (int64, error) {
	f.legacy = []any{after, discount, tz}
	return 2, nil
}
func (f *fake) SaveRequestRule(context.Context, int64, models.RequestRuleInput, int64) error {
	f.saved++
	return nil
}
func (f *fake) SetDiscountVariants(context.Context, models.DiscountVariants) error {
	f.saved++
	return nil
}

func ptr[T any](v T) *T { return &v }

// The rules: У-1 the default one (by the rule of the product, a photo), У-2 — two days left at most, up to 1000 ₽,
// without a delay; С-1 is off.
func rules() []models.RequestRule {
	return []models.RequestRule{
		{ID: 1, Code: "У-1", RequestRuleInput: models.RequestRuleInput{Kind: "markdown", Enabled: true, Default: true, Reasons: []int64{10, 11}, Life: "item", Photo: true, Discount: ptr(30), Delay: 15}},
		{ID: 2, Code: "У-2", RequestRuleInput: models.RequestRuleInput{Kind: "markdown", Enabled: true, Reasons: []int64{10}, Life: "days", Days: ptr(2), MaxSum: ptr(1000.0), Discount: ptr(50)}},
		{ID: 3, Code: "С-1", RequestRuleInput: models.RequestRuleInput{Kind: "writeoff", Default: true, Reasons: []int64{20}, Life: "item"}},
	}
}

// While the rules are off everything is as before: the markdowns are approved 20 minutes after with 30%, the stores
// choose no reason, the office is told the time for the markdowns nobody decided.
func TestRulesOff(t *testing.T) {
	ctx := context.Background()
	f := &fake{rules: rules(), reasons: []models.RequestReason{{ID: 10, Enabled: true}}}
	s := New(f, "Europe/Moscow")
	if n, err := s.ApproveDue(ctx); err != nil || n != 2 || f.legacy[0] != 20*time.Minute || f.legacy[1] != 30 || f.legacy[2] != "Europe/Moscow" {
		t.Fatalf("approve due: %d %v %v", n, err, f.legacy)
	}
	if v, err := s.StoreReasons(ctx, "return"); err != nil || v.Required || len(v.Reasons) != 0 {
		t.Fatalf("reasons: %+v %v", v, err)
	}
	at := "2026-12-22T23:50:00"
	list, err := s.Plan(ctx, []models.Markdown{
		{ID: 1, Kind: "markdown", Status: "pending", StatusAt: at}, {ID: 2, Kind: "markdown", Status: "pending", StatusAt: at, Manual: true},
		{ID: 3, Kind: "return", Status: "pending", StatusAt: at}, {ID: 4, Kind: "markdown", Status: "approved", StatusAt: at}, {ID: 5, Kind: "markdown", Status: "pending", StatusAt: at, Judged: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"2026-12-23T00:10:00", "", "", "", ""} {
		if list[i].AutoAt != want {
			t.Errorf("%d: %q, want %q", i, list[i].AutoAt, want)
		}
	}
}

// By the rules a request is looked at once after the delay of its rule: the one that meets the rule of its product is
// approved, another one is left to the office; those not due yet and those taken over by the office stay.
func TestApproveByRules(t *testing.T) {
	ok := models.RequestFacts{Kind: "markdown", Reason: 10, Left: 3, Photos: 1, Waits: 15, Mode: "auto", Days: 5, StatusAt: "2026-12-22T10:00:00"}
	with := func(id int64, change func(*models.RequestFacts)) models.RequestFacts {
		v := ok
		v.ID = id
		change(&v)
		return v
	}
	f := &fake{on: true, rules: rules(), approved: map[int64]string{}, facts: []models.RequestFacts{
		with(1, func(v *models.RequestFacts) {}),
		with(2, func(v *models.RequestFacts) { v.Waits = 14 }),
		with(3, func(v *models.RequestFacts) { v.Photos = 0 }),
		with(4, func(v *models.RequestFacts) { v.Reason = 0 }),
		with(5, func(v *models.RequestFacts) { v.Left = 6 }),
		with(6, func(v *models.RequestFacts) { v.Left = -1 }),
		with(7, func(v *models.RequestFacts) { v.Mode, v.Waits = "approve", 1 }),
		with(8, func(v *models.RequestFacts) { v.Mode, v.Waits = "", 0.5 }),
		with(9, func(v *models.RequestFacts) { v.Manual = true }),
		with(10, func(v *models.RequestFacts) { v.Judged = true }),
		with(11, func(v *models.RequestFacts) { v.Rule, v.Left, v.Photos, v.Sum, v.Waits = 2, 2, 0, ptr(1000.0), 1 }),
		with(12, func(v *models.RequestFacts) { v.Rule, v.Left, v.Sum, v.Waits = 2, 2, ptr(1000.5), 1 }),
		with(13, func(v *models.RequestFacts) { v.Rule, v.Left, v.Waits = 2, 2, 1 }),
		with(14, func(v *models.RequestFacts) { v.Kind, v.Reason, v.Left = "writeoff", 20, -1 }),
		with(15, func(v *models.RequestFacts) { v.Kind = "return" }),
	}}
	s := New(f, "UTC")
	n, err := s.ApproveDue(context.Background())
	if err != nil || n != 2 || len(f.approved) != 2 || f.approved[1] != "У-1" || f.approved[11] != "У-2" {
		t.Fatalf("approved: %d %v %v", n, f.approved, err)
	}
	if !slices.Equal(f.judged, []int64{3, 4, 5, 6, 7, 12, 13, 14, 15}) {
		t.Fatalf("judged: %v", f.judged)
	}
	if f.legacy != nil {
		t.Fatal("the approval without the rules ran")
	}
	// The office sees the time and the rule of those that would be approved.
	list := []models.Markdown{}
	for _, id := range []int64{1, 2, 3, 11} {
		list = append(list, models.Markdown{ID: id, Kind: "markdown", Status: "pending"})
	}
	list, err = s.Plan(context.Background(), list)
	if err != nil || list[1].AutoAt != "2026-12-22T10:15:00" || list[1].Rule != "У-1" || list[2].AutoAt != "" || list[2].Rule != "" || list[3].AutoAt != "2026-12-22T10:01:00" || list[3].Rule != "У-2" {
		t.Fatalf("plan: %+v %v", list, err)
	}
}

// The office is told why a request is not approved.
func TestVerdict(t *testing.T) {
	f := &fake{on: true, rules: rules(), facts: []models.RequestFacts{{ID: 1, Kind: "markdown", Reason: 11, Left: 9, Mode: "auto", Days: 5}}}
	v, err := New(f, "UTC").Verdict(context.Background(), 1)
	want := []models.RequestCheck{{Kind: "reason", OK: true}, {Kind: "life"}, {Kind: "photo"}}
	if err != nil || v.Rule == nil || v.Rule.Code != "У-1" || v.Blocked != "" || !slices.Equal(v.Checks, want) {
		t.Fatalf("verdict: %+v %v", v, err)
	}
	for change, blocked := range map[*models.RequestFacts]string{
		{Kind: "markdown"}:                             blockUnset,
		{Kind: "markdown", Mode: "none"}:               blockOffice,
		{Kind: "writeoff", Mode: "auto"}:               blockOff,
		{Kind: "return", Mode: "auto"}:                 blockNone,
		{Kind: "markdown", Mode: "auto", Manual: true}: blockManual,
		{Kind: "markdown", Mode: "auto", Judged: true}: blockJudged,
	} {
		if got := judge(f.rules, *change); got.Blocked != blocked {
			t.Errorf("%+v: %q, want %q", *change, got.Blocked, blocked)
		}
	}
	f.facts = nil
	if _, err = New(f, "UTC").Verdict(context.Background(), 1); !errors.Is(err, services.ErrConflict) {
		t.Fatalf("a request not pending: %v", err)
	}
}

func TestSaveRuleAndDiscounts(t *testing.T) {
	ctx := context.Background()
	good := models.RequestRuleInput{Kind: "markdown", Reasons: []int64{1}, Discount: ptr(30), Delay: 15}
	for name, c := range map[string]struct {
		change func(*models.RequestRuleInput)
		ok     bool
	}{
		"good":                 {func(*models.RequestRuleInput) {}, true},
		"no reason":            {func(v *models.RequestRuleInput) { v.Reasons = nil }, false},
		"a reason twice":       {func(v *models.RequestRuleInput) { v.Reasons = []int64{1, 1} }, false},
		"no discount":          {func(v *models.RequestRuleInput) { v.Discount = nil }, false},
		"a return discounted":  {func(v *models.RequestRuleInput) { v.Kind = "return" }, false},
		"days without life":    {func(v *models.RequestRuleInput) { v.Days = ptr(3) }, false},
		"life without days":    {func(v *models.RequestRuleInput) { v.Life = "days" }, false},
		"days":                 {func(v *models.RequestRuleInput) { v.Life, v.Days = "days", ptr(3) }, true},
		"a write-off by days":  {func(v *models.RequestRuleInput) { v.Kind, v.Discount, v.Life, v.Days = "writeoff", nil, "days", ptr(3) }, false},
		"a write-off":          {func(v *models.RequestRuleInput) { v.Kind, v.Discount, v.Life = "writeoff", nil, "item" }, true},
		"no sum":               {func(v *models.RequestRuleInput) { v.MaxSum = ptr(0.0) }, false},
		"a delay over the day": {func(v *models.RequestRuleInput) { v.Delay = 1441 }, false},
	} {
		in := good
		c.change(&in)
		if err := New(&fake{}, "UTC").SaveRule(ctx, 0, in, 1); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	variants := func() models.DiscountVariants {
		return models.DiscountVariants{Default: 1, List: []models.DiscountVariant{{Name: "а", Percent: 20, On: true}, {Name: "б", Percent: 30, On: true}, {Name: "в", Percent: 50, On: true}, {Name: "г", Percent: 70, On: false}, {Name: "д", Percent: 80, On: false}}}
	}
	s := New(&fake{}, "UTC")
	if err := s.SetDiscounts(ctx, variants()); err != nil {
		t.Fatal(err)
	}
	for i, change := range []func(*models.DiscountVariants){
		func(v *models.DiscountVariants) { v.Default = 3 }, func(v *models.DiscountVariants) { v.List = v.List[:4] },
		func(v *models.DiscountVariants) { v.List[0].Percent = 30 }, func(v *models.DiscountVariants) { v.List[0].Name = " " }, func(v *models.DiscountVariants) { v.List[4].Percent = 100 },
	} {
		v := variants()
		change(&v)
		if err := s.SetDiscounts(ctx, v); !errors.Is(err, services.ErrInvalid) {
			t.Errorf("%d: %v", i, err)
		}
	}
}
