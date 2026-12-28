package postgres

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

// «Правила и сроки»: the reasons and the rules of the migration, their changes, the facts of a pending request by the
// rule of the product, the approval by a rule with its counters and the cancelled one.
func TestRequestRules(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const tz = "UTC"
	const store, product = "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-0000000000a1"
	for _, q := range []string{
		`INSERT INTO stores(id,code,name,address,price_type) VALUES('` + store + `','001','Первая','','00000000-0000-0000-0000-0000000000b1')`,
		`INSERT INTO products(id,code,name,parent_id,marking_type,is_weight) VALUES('` + product + `','ЦБ-1','Форель х/к','00000000-0000-0000-0000-000000000000','',false)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	var user int64
	if err := s.db.QueryRowContext(ctx, "INSERT INTO users(name,user_token,password) VALUES('Соколов','seller','x') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	setup := func() models.RequestRules {
		t.Helper()
		v, err := s.RequestRules(ctx, tz)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	rule := func(code string) models.RequestRule {
		t.Helper()
		for _, v := range setup().Rules {
			if v.Code == code {
				return v
			}
		}
		t.Fatalf("no rule %s", code)
		return models.RequestRule{}
	}
	reason := func(kind, name string) models.RequestReason {
		t.Helper()
		for _, v := range setup().Reasons {
			if v.Kind == kind && v.Name == name {
				return v
			}
		}
		t.Fatalf("no reason %s", name)
		return models.RequestReason{}
	}
	v := setup()
	if v.On || len(v.Reasons) != 12 || len(v.Rules) != 3 || len(v.Discounts.List) != 5 || v.Discounts.List[v.Discounts.Default].Percent != 30 {
		t.Fatalf("setup: %+v", v)
	}
	if err := s.SetRequestRulesOn(ctx, true); err != nil || !setup().On {
		t.Fatalf("on: %v", err)
	}

	// The reasons: a new one, the same name in the kind, «Другое» and one in use stay.
	if err := s.SaveRequestReason(ctx, 0, models.RequestReasonInput{Kind: "markdown", Name: "Сезон", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRequestReason(ctx, 0, models.RequestReasonInput{Kind: "markdown", Name: "сезон", Enabled: true}); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("the same name: %v", err)
	}
	season, expires, other := reason("markdown", "Сезон"), reason("markdown", "Истекает срок"), reason("markdown", "Другое")
	if err := s.SaveRequestReason(ctx, other.ID, models.RequestReasonInput{Kind: "markdown", Name: "Иное", Enabled: true}); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("other renamed: %v", err)
	}
	if err := s.DeleteRequestReason(ctx, expires.ID); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("a reason of a rule removed: %v", err)
	}
	if err := s.DeleteRequestReason(ctx, 9999); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("an unknown reason removed: %v", err)
	}

	// The rules: the next code, the default one is replaced by another one only, «Другое» and a reason of another kind.
	discount, days := 50, 5
	in := models.RequestRuleInput{Kind: "markdown", Enabled: true, Reasons: []int64{season.ID}, Life: "days", Days: &days, Discount: &discount, Delay: 0}
	if err := s.SaveRequestRule(ctx, 0, in, user); err != nil {
		t.Fatal(err)
	}
	second, first := rule("У-2"), rule("У-1")
	if second.Default || !first.Default || *second.Discount != 50 || *second.Days != 5 {
		t.Fatalf("rules: %+v %+v", first, second)
	}
	for _, id := range []int64{other.ID, reason("return", "Брак поставщика").ID} {
		bad := in
		bad.Reasons = []int64{id}
		if err := s.SaveRequestRule(ctx, 0, bad, user); !errors.Is(err, storage.ErrInvalid) {
			t.Fatalf("a reason not of the rule: %v", err)
		}
	}
	keep := first.RequestRuleInput
	keep.Default = false
	if err := s.SaveRequestRule(ctx, first.ID, keep, user); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("the default rule left without another: %v", err)
	}
	in.Default = true
	if err := s.SaveRequestRule(ctx, second.ID, in, user); err != nil || !rule("У-2").Default || rule("У-1").Default {
		t.Fatalf("another default rule: %v", err)
	}
	keep.Default = true
	if err := s.SaveRequestRule(ctx, first.ID, keep, user); err != nil {
		t.Fatal(err)
	}

	// The rule of a product: a rule of another kind is invalid, a chosen one is not removed.
	id := uuid.MustParse(product)
	set := func(rule int64) error {
		return s.SetShelfLifeRule(ctx, false, id, models.ShelfLifeRuleInput{Rule: models.ShelfLifeRule{
			Markdown: &models.ShelfLifeMarkdown{Mode: "auto", Days: 4, Rule: rule}, Writeoff: &models.ShelfLifeWriteoff{Utilization: "store", Result: "store", Mode: "approve"}}}, user)
	}
	if err := set(rule("С-1").ID); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("a rule of another kind: %v", err)
	}
	if err := set(second.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRequestRule(ctx, second.ID); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("a chosen rule removed: %v", err)
	}

	// The requests: the reason of the kind, «Другое» with a comment only.
	today := time.Now().UTC()
	day := func(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") }
	send := func(kind string, produced int, reason *int64, comment string) (int64, error) {
		return s.AddMarkdown(ctx, models.MarkdownInput{Kind: kind, StoreID: store, ProductID: product, Quantity: 2, Produced: day(produced), Expires: day(3), ReasonID: reason, Comment: comment}, user, tz)
	}
	if _, err := send("return", -10, &season.ID, ""); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("a reason of another kind: %v", err)
	}
	if _, err := send("markdown", -10, &other.ID, ""); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("other without a comment: %v", err)
	}
	request, err := send("markdown", -10, &season.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	old, err := send("markdown", -11, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	writeoff, err := send("writeoff", -10, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	facts, err := s.RequestFacts(ctx, nil, "", tz)
	if err != nil || len(facts) != 3 {
		t.Fatalf("facts: %+v %v", facts, err)
	}
	if f := facts[0]; f.ID != request || f.Reason != season.ID || f.Left != 3 || f.Photos != 0 || f.Sum != nil || f.Mode != "auto" || f.Days != 4 || f.Rule != second.ID || f.Manual || f.Judged || f.Waits < 0 || f.Waits > 5 {
		t.Fatalf("facts of the markdown: %+v", f)
	}
	if f := facts[2]; f.ID != writeoff || f.Mode != "approve" || f.Reason != 0 {
		t.Fatalf("facts of the write-off: %+v", f)
	}
	if facts, err = s.RequestFacts(ctx, []int64{writeoff}, "markdown", tz); err != nil || len(facts) != 0 {
		t.Fatalf("facts of another kind: %+v %v", facts, err)
	}

	// The approval by a rule, once; the counters; the office cancels it.
	if ok, err := s.ApproveByRule(ctx, request, second, tz); err != nil || !ok {
		t.Fatalf("approve: %v %v", ok, err)
	}
	if ok, err := s.ApproveByRule(ctx, request, second, tz); err != nil || ok {
		t.Fatalf("approve again: %v %v", ok, err)
	}
	m, err := s.Markdown(ctx, request, tz)
	if err != nil || m.Status != "approved" || m.StatusBy != "" || *m.Discount != 50 || m.Rule != "У-2" || m.Review || m.Reason != "Сезон" {
		t.Fatalf("approved: %+v %v", m, err)
	}
	if r := rule("У-2"); r.Hits != 1 || r.Undone != 0 || !r.Used {
		t.Fatalf("hits: %+v", r)
	}
	if err = s.RevokeGoodsRequest(ctx, request, user, tz); err != nil {
		t.Fatal(err)
	}
	if r := rule("У-2"); r.Hits != 1 || r.Undone != 1 {
		t.Fatalf("undone: %+v", r)
	}
	if m, err = s.Markdown(ctx, request, tz); err != nil || m.Rule != "" || !m.Manual || !m.Review {
		t.Fatalf("revoked: %+v %v", m, err)
	}
	events, err := s.GoodsRequestHistory(ctx, request)
	if err != nil || !slices.ContainsFunc(events, func(e models.RequestEvent) bool { return e.Status == "approved" && e.Rule == "У-2" && e.By == "" }) {
		t.Fatalf("history: %+v %v", events, err)
	}
	// A request left to the office is not approved by a rule, nor without the rules when they are turned off.
	if err = s.JudgeRequests(ctx, []int64{old}, tz); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ApproveByRule(ctx, old, first, tz); err != nil || ok {
		t.Fatalf("judged approved: %v %v", ok, err)
	}
	if n, err := s.ApproveDueMarkdowns(ctx, 0, 30, tz); err != nil || n != 0 {
		t.Fatalf("judged approved without the rules: %d %v", n, err)
	}
	// Any pending request is held; a used rule and a reason with requests stay.
	if err = s.HoldGoodsRequest(ctx, writeoff, user, tz); err != nil {
		t.Fatal(err)
	}
	if err = set(0); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteRequestRule(ctx, second.ID); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("a used rule removed: %v", err)
	}
	if r := reason("markdown", "Сезон"); r.Requests != 1 {
		t.Fatalf("requests of the reason: %+v", r)
	}

	// A new percent of a variant moves the rules having it; swapped percents move at once.
	d := setup().Discounts
	d.List[1].Percent, d.List[2].Percent = 50, 30
	if err = s.SetDiscountVariants(ctx, d); err != nil {
		t.Fatal(err)
	}
	if *rule("У-1").Discount != 50 || *rule("У-2").Discount != 30 {
		t.Fatalf("discounts of the rules: %d %d", *rule("У-1").Discount, *rule("У-2").Discount)
	}
}
