// Package shelflife keeps the shelf life of the products and the rules of the network for them («АРМ товароведа» →
// «Сроки годности») and the store task «Контроль сроков годности».
package shelflife

import (
	"context"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type Storage interface {
	ShelfLifeSetup(context.Context) (models.ShelfLifeSetup, error)
	SetShelfLifeSettings(context.Context, models.ShelfLifeSettings) error
	SaveMarkdownScheme(context.Context, models.MarkdownScheme) (models.MarkdownScheme, error)
	DeleteMarkdownScheme(context.Context, int64) error
	SetShelfLifeRule(context.Context, bool, uuid.UUID, models.ShelfLifeRuleInput, int64) error
	SetShelfLifeRules(context.Context, models.ShelfLifeRulesInput, int64) error
	ShelfLifeTask(context.Context, int64, string) (models.ShelfLifeTask, error)
	SetShelfLifeItem(context.Context, int64, uuid.UUID, []models.ShelfLifeLot, int64, string) (string, error)
	ShelfLifeTasks(context.Context, int, string) (models.ShelfLifeTasks, error)
}

type Service struct {
	storage  Storage
	timezone string
}

func New(s Storage, timezone string) *Service { return &Service{storage: s, timezone: timezone} }

const (
	maxDays     = 9999
	maxSteps    = 4
	maxLots     = 50
	maxQuantity = 1_000_000
	classCount  = 5
	maxClass    = 40
	maxReport   = 31
)

var clock = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

func (s *Service) today() time.Time {
	now := time.Now()
	if loc, err := time.LoadLocation(s.timezone); err == nil {
		now = now.In(loc)
	}
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// Setup is the section «Настройка сроков годности».
func (s *Service) Setup(ctx context.Context) (models.ShelfLifeSetup, error) {
	v, err := s.storage.ShelfLifeSetup(ctx)
	return v, services.PersonnelError(err)
}

// SetSettings replaces the classes of the shelf life (five, the first four with growing days, the last one with none,
// at least one on) and the time the store task is due by.
func (s *Service) SetSettings(ctx context.Context, v models.ShelfLifeSettings) error {
	if len(v.Classes) != classCount || !clock.MatchString(v.TaskDue) {
		return services.ErrInvalid
	}
	on, prev := false, 0
	for i := range v.Classes {
		c := &v.Classes[i]
		c.Name = strings.TrimSpace(c.Name)
		last := i == classCount-1
		if c.Name == "" || utf8.RuneCountInString(c.Name) > maxClass || last != (c.Days == nil) || c.Days != nil && (*c.Days <= prev || *c.Days > maxDays) {
			return services.ErrInvalid
		}
		if c.Days != nil {
			prev = *c.Days
		}
		on = on || c.On
	}
	if !on {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.SetShelfLifeSettings(ctx, v))
}

// validSteps checks the steps of a scheme: one to four, the first without days, the next ones with fewer days before
// the expiry each and a greater percent, every percent from 1 to 99.
func validSteps(steps []models.MarkdownStep) bool {
	if len(steps) == 0 || len(steps) > maxSteps {
		return false
	}
	for i, v := range steps {
		if v.Percent < 1 || v.Percent > 99 || (i == 0) != (v.Days == nil) {
			return false
		}
		if i > 0 && (*v.Days < 0 || *v.Days > maxDays || v.Percent <= steps[i-1].Percent || i > 1 && *v.Days >= *steps[i-1].Days) {
			return false
		}
	}
	return true
}

// SaveScheme adds a scheme of the markdown (id 0) or replaces its steps.
func (s *Service) SaveScheme(ctx context.Context, v models.MarkdownScheme) (models.MarkdownScheme, error) {
	if v.ID < 0 || !validSteps(v.Steps) {
		return v, services.ErrInvalid
	}
	v, err := s.storage.SaveMarkdownScheme(ctx, v)
	return v, services.PersonnelError(err)
}

// DeleteScheme removes a scheme no rule uses.
func (s *Service) DeleteScheme(ctx context.Context, id int64) error {
	if id <= 0 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.DeleteMarkdownScheme(ctx, id))
}

func days(v int, min int) bool { return v >= min && v <= maxDays }

func validApproval(mode string, rule int64) bool { return rule == 0 || rule > 0 && mode == "auto" }

// validRule checks the parts of the rules set (see models.ShelfLifeRule); a mode without days has none, a rule of the
// approval is chosen for the automatic mode only.
func validRule(r models.ShelfLifeRule) bool {
	if a := r.Accept; a != nil && !(a.Mode == "pct" && a.Value >= 1 && a.Value <= 100 || a.Mode == "days" && days(a.Value, 1)) {
		return false
	}
	if t := r.Task; t != nil && !(t.Mode == "always" && t.Days == 0 || t.Mode == "manual" && t.Days == 0 || t.Mode == "left" && days(t.Days, 1)) {
		return false
	}
	if v := r.Return; v != nil && (!validApproval(v.Mode, v.Rule) || !(v.Mode == "none" && v.Days == 0 || (v.Mode == "approve" || v.Mode == "auto") && days(v.Days, 0))) {
		return false
	}
	if m := r.Markdown; m != nil && (!validApproval(m.Mode, m.Rule) || !(m.Mode == "none" && m.Days == 0 && m.Scheme == 0 || (m.Mode == "approve" || m.Mode == "auto") && m.Scheme >= 0 && days(m.Days, 0))) {
		return false
	}
	if w := r.Writeoff; w != nil && (!validApproval(w.Mode, w.Rule) || w.Mode != "" && w.Mode != "approve" && w.Mode != "auto" || !((w.Utilization == "store" || w.Utilization == "hand") && (w.Result == "store" || w.Result == "office") && w.Compensation >= 0 && w.Compensation <= 100)) {
		return false
	}
	return true
}

// SetRule replaces the rules of a group of the own hierarchy (group) or of a product; the shelf life (1–9999 days) is of a
// product only.
func (s *Service) SetRule(ctx context.Context, group bool, id uuid.UUID, in models.ShelfLifeRuleInput, user int64) error {
	if id == uuid.Nil || user <= 0 || !validRule(in.Rule) || in.ShelfLife != nil && (group || !days(*in.ShelfLife, 1)) {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.SetShelfLifeRule(ctx, group, id, in, user))
}

// maxProducts is how many products are changed at once.
const maxProducts = 10000

// SetRules changes some parts of the rules of many products at once: of all of them or of none. A part is set or given
// back to the classifier, at least one is changed.
func (s *Service) SetRules(ctx context.Context, in models.ShelfLifeRulesInput, user int64) error {
	set := map[string]bool{"accept": in.Set.Accept != nil, "task": in.Set.Task != nil, "return": in.Set.Return != nil, "markdown": in.Set.Markdown != nil, "writeoff": in.Set.Writeoff != nil}
	for _, part := range in.Clear {
		if used, known := set[part]; !known || used {
			return services.ErrInvalid
		}
	}
	if len(in.Clear) == 0 && in.Set == (models.ShelfLifeRule{}) || user <= 0 || len(in.Products) == 0 || len(in.Products) > maxProducts || !validRule(in.Set) {
		return services.ErrInvalid
	}
	seen := make(map[uuid.UUID]bool, len(in.Products))
	for _, id := range in.Products {
		if id == uuid.Nil || seen[id] {
			return services.ErrInvalid
		}
		seen[id] = true
	}
	return services.PersonnelError(s.storage.SetShelfLifeRules(ctx, in, user))
}

// Task is the store screen of a task «Контроль сроков годности».
func (s *Service) Task(ctx context.Context, id int64) (models.ShelfLifeTask, error) {
	if id <= 0 {
		return models.ShelfLifeTask{}, services.ErrInvalid
	}
	v, err := s.storage.ShelfLifeTask(ctx, id, s.timezone)
	return v, services.PersonnelError(err)
}

// SetItem saves the dates of a position and returns the status of the task: up to 50 dates, each a production date not
// after today, once, with a quantity from 0 (sold out) with up to three decimals; an action is markdown, return or
// writeoff, a request is given with an action only.
func (s *Service) SetItem(ctx context.Context, id int64, product uuid.UUID, in models.ShelfLifeItemInput, user int64) (string, error) {
	if id <= 0 || product == uuid.Nil || user <= 0 || len(in.Lots) > maxLots {
		return "", services.ErrInvalid
	}
	today, seen := s.today(), map[string]bool{}
	for _, l := range in.Lots {
		produced, err := time.Parse(time.DateOnly, l.Produced)
		if err != nil || produced.After(today) || seen[l.Produced] || !(l.Quantity >= 0) || l.Quantity > maxQuantity ||
			math.Abs(l.Quantity*1000-math.Round(l.Quantity*1000)) > 1e-6 || l.Action != "" && l.Action != models.RequestMarkdown && l.Action != models.RequestReturn && l.Action != models.RequestWriteOff ||
			l.MarkdownID != nil && (l.Action == "" || *l.MarkdownID <= 0) {
			return "", services.ErrInvalid
		}
		seen[l.Produced] = true
	}
	if in.Lots == nil {
		in.Lots = []models.ShelfLifeLot{}
	}
	v, err := s.storage.SetShelfLifeItem(ctx, id, product, in.Lots, user, s.timezone)
	return v, services.PersonnelError(err)
}

// Tasks is the store tasks of today and the days before (0–31).
func (s *Service) Tasks(ctx context.Context, days int) (models.ShelfLifeTasks, error) {
	if days < 0 || days > maxReport {
		return models.ShelfLifeTasks{}, services.ErrInvalid
	}
	v, err := s.storage.ShelfLifeTasks(ctx, days, s.timezone)
	return v, services.PersonnelError(err)
}
