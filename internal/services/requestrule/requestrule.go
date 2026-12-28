// Package requestrule keeps the typical reasons of the requests of the stores and the rules by which RMS approves them
// («АРМ товароведа» → «Правила и сроки»), and approves the requests that are due.
//
// While the rules are off any markdown is approved AutoApproveAfter after it is sent with the AutoDiscount and the
// returns and the write-offs wait for the office. When they are on, a request is looked at once, after the delay of its
// rule: the product must have the automatic approval for the kind, the rule is the one chosen for the product or the
// default one of the kind; a request that does not meet it is left to the office.
package requestrule

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"rms/internal/domain/models"
	"rms/internal/services"
)

// Without the rules a pending markdown is approved this long after it is sent, with this discount (%).
const (
	AutoApproveAfter = 20 * time.Minute
	AutoDiscount     = 30
)

// settle is the least delay of the approval by a rule, minutes: the store adds the photos right after the request.
const settle = 1

const (
	maxReason   = 100
	maxVariant  = 40
	variants    = 5
	maxDelay    = 1440
	maxDays     = 9999
	maxSum      = 10_000_000
	maxReasons  = 100
	moment      = "2006-01-02T15:04:05"
	blockUnset  = "unset"
	blockOffice = "office"
	blockOff    = "off"
	blockNone   = "none"
	blockManual = "manual"
	blockJudged = "judged"
)

type Storage interface {
	RequestRules(context.Context, string) (models.RequestRules, error)
	RequestRulesOn(context.Context) (bool, error)
	SetRequestRulesOn(context.Context, bool) error
	RequestReasons(context.Context, string) ([]models.RequestReason, error)
	SaveRequestReason(context.Context, int64, models.RequestReasonInput) error
	DeleteRequestReason(context.Context, int64) error
	SaveRequestRule(context.Context, int64, models.RequestRuleInput, int64) error
	DeleteRequestRule(context.Context, int64) error
	SetDiscountVariants(context.Context, models.DiscountVariants) error
	RequestFacts(context.Context, []int64, string, string) ([]models.RequestFacts, error)
	ApproveByRule(context.Context, int64, models.RequestRule, string) (bool, error)
	JudgeRequests(context.Context, []int64, string) error
	ApproveDueMarkdowns(context.Context, time.Duration, int, string) (int64, error)
}

type Service struct {
	storage  Storage
	timezone string
}

func New(s Storage, timezone string) *Service { return &Service{storage: s, timezone: timezone} }

func validKind(kind string) bool {
	return kind == models.RequestMarkdown || kind == models.RequestReturn || kind == models.RequestWriteOff
}

// Setup is the reasons, the rules and the discounts of the section, with the switch.
func (s *Service) Setup(ctx context.Context) (models.RequestRules, error) {
	v, err := s.storage.RequestRules(ctx, s.timezone)
	return v, services.PersonnelError(err)
}

// SetOn turns the approval by the rules (and the choice of a reason in the stores) on or off.
func (s *Service) SetOn(ctx context.Context, on bool) error {
	return services.PersonnelError(s.storage.SetRequestRulesOn(ctx, on))
}

// StoreReasons is the reasons a store chooses from for a request of the kind: none while the rules are off.
func (s *Service) StoreReasons(ctx context.Context, kind string) (models.StoreReasons, error) {
	out := models.StoreReasons{Reasons: []models.RequestReason{}}
	if kind == "" {
		kind = models.RequestMarkdown
	}
	if !validKind(kind) {
		return out, services.ErrInvalid
	}
	on, err := s.storage.RequestRulesOn(ctx)
	if err != nil || !on {
		return out, services.PersonnelError(err)
	}
	reasons, err := s.storage.RequestReasons(ctx, kind)
	if err != nil {
		return out, services.PersonnelError(err)
	}
	out.Required = true
	for _, v := range reasons {
		if v.Enabled {
			v.Requests = 0
			out.Reasons = append(out.Reasons, v)
		}
	}
	return out, nil
}

// SaveReason adds a reason (id 0) or renames, hides or shows it.
func (s *Service) SaveReason(ctx context.Context, id int64, in models.RequestReasonInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if id < 0 || !validKind(in.Kind) || in.Name == "" || utf8.RuneCountInString(in.Name) > maxReason {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.SaveRequestReason(ctx, id, in))
}

// DeleteReason removes a reason no request and no rule has.
func (s *Service) DeleteReason(ctx context.Context, id int64) error {
	if id <= 0 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.DeleteRequestReason(ctx, id))
}

// validRule checks a rule: at least one reason, each once; the days for the condition LifeDays only, which a write-off
// has not (its goods are expired); a discount for a markdown only.
func validRule(r models.RequestRuleInput) bool {
	if !validKind(r.Kind) || len(r.Reasons) == 0 || len(r.Reasons) > maxReasons || r.Delay < 0 || r.Delay > maxDelay {
		return false
	}
	for i, id := range r.Reasons {
		if id <= 0 || slices.Contains(r.Reasons[:i], id) {
			return false
		}
	}
	switch r.Life {
	case "", models.LifeItem:
		if r.Days != nil {
			return false
		}
	case models.LifeDays:
		if r.Kind == models.RequestWriteOff || r.Days == nil || *r.Days < 0 || *r.Days > maxDays {
			return false
		}
	default:
		return false
	}
	if r.MaxSum != nil && !(*r.MaxSum > 0 && *r.MaxSum <= maxSum) {
		return false
	}
	return (r.Kind == models.RequestMarkdown) == (r.Discount != nil) && (r.Discount == nil || *r.Discount >= 1 && *r.Discount <= 99)
}

// SaveRule adds a rule (id 0) or replaces it.
func (s *Service) SaveRule(ctx context.Context, id int64, in models.RequestRuleInput, user int64) error {
	if id < 0 || user <= 0 || !validRule(in) {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.SaveRequestRule(ctx, id, in, user))
}

// DeleteRule removes a rule never used, not the default one and not chosen anywhere.
func (s *Service) DeleteRule(ctx context.Context, id int64) error {
	if id <= 0 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.DeleteRequestRule(ctx, id))
}

// SetDiscounts replaces the variants of the discount: five with different percents, the default one is in use.
func (s *Service) SetDiscounts(ctx context.Context, v models.DiscountVariants) error {
	if len(v.List) != variants || v.Default < 0 || v.Default >= variants || !v.List[v.Default].On {
		return services.ErrInvalid
	}
	seen := map[int]bool{}
	for i := range v.List {
		x := &v.List[i]
		x.Name = strings.TrimSpace(x.Name)
		if x.Name == "" || utf8.RuneCountInString(x.Name) > maxVariant || x.Percent < 1 || x.Percent > 99 || seen[x.Percent] {
			return services.ErrInvalid
		}
		seen[x.Percent] = true
	}
	return services.PersonnelError(s.storage.SetDiscountVariants(ctx, v))
}

// Test counts the requests of the kind of a rule waiting for approval and those that meet it (whatever the rule of their
// product is).
func (s *Service) Test(ctx context.Context, in models.RequestRuleInput) (models.RequestRuleTest, error) {
	if !validRule(in) {
		return models.RequestRuleTest{}, services.ErrInvalid
	}
	facts, err := s.storage.RequestFacts(ctx, nil, in.Kind, s.timezone)
	if err != nil {
		return models.RequestRuleTest{}, services.PersonnelError(err)
	}
	out := models.RequestRuleTest{All: len(facts)}
	for _, f := range facts {
		if met(checks(in, f)) {
			out.Fits++
		}
	}
	return out, nil
}

// Verdict tells how the rules look at a pending request (another one is a conflict).
func (s *Service) Verdict(ctx context.Context, id int64) (models.RequestVerdict, error) {
	if id <= 0 {
		return models.RequestVerdict{}, services.ErrInvalid
	}
	facts, err := s.storage.RequestFacts(ctx, []int64{id}, "", s.timezone)
	if err != nil {
		return models.RequestVerdict{}, services.PersonnelError(err)
	}
	if len(facts) == 0 {
		return models.RequestVerdict{}, services.ErrConflict
	}
	setup, err := s.storage.RequestRules(ctx, s.timezone)
	if err != nil {
		return models.RequestVerdict{}, services.PersonnelError(err)
	}
	return judge(setup.Rules, facts[0]), nil
}

// checks gives the conditions of a rule with their results for a request.
func checks(r models.RequestRuleInput, f models.RequestFacts) []models.RequestCheck {
	out := []models.RequestCheck{{Kind: "reason", OK: slices.Contains(r.Reasons, f.Reason)}}
	if r.Life != "" {
		days := f.Days
		if r.Life == models.LifeDays && r.Days != nil {
			days = *r.Days
		}
		ok := false
		switch f.Kind {
		case models.RequestMarkdown:
			ok = f.Left >= 0 && f.Left <= days
		case models.RequestReturn:
			ok = f.Left >= days
		case models.RequestWriteOff:
			ok = f.Left < 0
		}
		out = append(out, models.RequestCheck{Kind: "life", OK: ok})
	}
	if r.Photo {
		out = append(out, models.RequestCheck{Kind: "photo", OK: f.Photos > 0})
	}
	if r.MaxSum != nil {
		out = append(out, models.RequestCheck{Kind: "sum", OK: f.Sum != nil && *f.Sum <= *r.MaxSum})
	}
	return out
}

func met(list []models.RequestCheck) bool {
	return !slices.ContainsFunc(list, func(c models.RequestCheck) bool { return !c.OK })
}

// judge looks at a request by the rule chosen for its product or by the default one of the kind.
func judge(rules []models.RequestRule, f models.RequestFacts) models.RequestVerdict {
	out := models.RequestVerdict{Checks: []models.RequestCheck{}}
	for i := range rules {
		if r := &rules[i]; r.Kind == f.Kind && (r.ID == f.Rule || r.Default && out.Rule == nil) {
			out.Rule = r
			if r.ID == f.Rule {
				break
			}
		}
	}
	if out.Rule != nil {
		out.Checks = checks(out.Rule.RequestRuleInput, f)
	}
	switch {
	case f.Manual:
		out.Blocked = blockManual
	case f.Mode == "":
		out.Blocked = blockUnset
	case f.Mode != "auto":
		out.Blocked = blockOffice
	case out.Rule == nil:
		out.Blocked = blockNone
	case !out.Rule.Enabled:
		out.Blocked = blockOff
	case f.Judged:
		out.Blocked = blockJudged
	}
	return out
}

func fits(v models.RequestVerdict) bool { return v.Blocked == "" && met(v.Checks) }

// ApproveDue approves the requests that are due (the scheduler job) and returns how many. By the rules every request is
// looked at once: approved, or left to the office — a rule changed or turned on later works for the new requests.
func (s *Service) ApproveDue(ctx context.Context) (int64, error) {
	setup, err := s.storage.RequestRules(ctx, s.timezone)
	if err != nil {
		return 0, err
	}
	if !setup.On {
		return s.storage.ApproveDueMarkdowns(ctx, AutoApproveAfter, AutoDiscount, s.timezone)
	}
	facts, err := s.storage.RequestFacts(ctx, nil, "", s.timezone)
	if err != nil {
		return 0, err
	}
	var count int64
	var left []int64
	var failed []error
	for _, f := range facts {
		if f.Manual || f.Judged {
			continue
		}
		v := judge(setup.Rules, f)
		if f.Waits < float64(delay(v)) {
			continue
		}
		if !fits(v) {
			left = append(left, f.ID)
			continue
		}
		ok, err := s.storage.ApproveByRule(ctx, f.ID, *v.Rule, s.timezone)
		if err != nil {
			failed = append(failed, err)
		} else if ok {
			count++
		}
	}
	if len(left) > 0 {
		failed = append(failed, s.storage.JudgeRequests(ctx, left, s.timezone))
	}
	return count, errors.Join(failed...)
}

// delay is how many minutes after it is sent a request is looked at.
func delay(v models.RequestVerdict) int {
	if v.Rule == nil || v.Blocked != "" {
		return settle
	}
	return max(v.Rule.Delay, settle)
}

// Plan tells the office when RMS approves the pending requests of the list and by which rule: those it would approve now.
func (s *Service) Plan(ctx context.Context, list []models.Markdown) ([]models.Markdown, error) {
	waiting := map[int64]*models.Markdown{}
	ids := []int64{}
	for i := range list {
		if v := &list[i]; v.Status == "pending" && !v.Manual && !v.Judged {
			waiting[v.ID] = v
			ids = append(ids, v.ID)
		}
	}
	if len(ids) == 0 {
		return list, nil
	}
	setup, err := s.storage.RequestRules(ctx, s.timezone)
	if err != nil {
		return list, services.PersonnelError(err)
	}
	if !setup.On {
		for _, v := range waiting {
			if v.Kind == models.RequestMarkdown {
				v.AutoAt = after(v.StatusAt, AutoApproveAfter)
			}
		}
		return list, nil
	}
	facts, err := s.storage.RequestFacts(ctx, ids, "", s.timezone)
	if err != nil {
		return list, services.PersonnelError(err)
	}
	for _, f := range facts {
		if v := judge(setup.Rules, f); fits(v) && waiting[f.ID] != nil {
			waiting[f.ID].AutoAt = after(f.StatusAt, time.Duration(delay(v))*time.Minute)
			waiting[f.ID].Rule = v.Rule.Code
		}
	}
	return list, nil
}

func after(at string, d time.Duration) string {
	t, err := time.Parse(moment, at)
	if err != nil {
		return ""
	}
	return t.Add(d).Format(moment)
}
