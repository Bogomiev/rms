// Package motivation keeps the motivation actions of «Планы продаж» → «Мотивационные акции» (a bonus to the sellers
// for the sales of some products) and gives a store the actions on its widget today.
package motivation

import (
	"context"
	"math"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type Storage interface {
	MotivationList(context.Context) ([]models.MotivationAction, []models.SalesPlanStore, error)
	MotivationAction(context.Context, int64) (models.MotivationAction, error)
	MotivationStoreActions(context.Context, string) ([]models.MotivationAction, error)
	SaveMotivation(context.Context, *models.MotivationAction, bool, int64) error
	SetMotivationResults(context.Context, int64, models.MotivationResults, int64) error
	DeleteMotivation(context.Context, int64) error
	MotivationProducts(context.Context, string, int) ([]models.MotivationProduct, error)
	AddMotivationFile(context.Context, models.MotivationFile) (models.MotivationFileRef, error)
	MotivationFile(context.Context, string) (models.MotivationFile, error)
	MotivationStoreExists(context.Context, string) (bool, error)
	MotivationMine(context.Context, string, string, string, string, []models.MotivationItem, string) (models.MotivationMine, error)
}

type Service struct {
	storage  Storage
	timezone string
}

func New(s Storage, timezone string) *Service { return &Service{storage: s, timezone: timezone} }

const (
	// MaxFileBytes is the largest file of an action.
	MaxFileBytes = 10 << 20
	maxName      = 80
	maxNote      = 500
	maxGroups    = 20
	maxGroupName = 30
	maxItems     = 300
	maxPay       = 1_000_000
	maxPercent   = 50
	maxWidget    = 28
	maxSub       = 40
	maxRows      = 5000
	maxText      = 200
	maxSearch    = 20
)

var (
	groupID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,20}$`)
	color   = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

// Today is the day of the scheduler timezone (YYYY-MM-DD).
func (s *Service) today() string {
	now := time.Now()
	if loc, err := time.LoadLocation(s.timezone); err == nil {
		now = now.In(loc)
	}
	return now.Format(time.DateOnly)
}

// Status of an action on the day: draft until published, then planned, active, finished by the dates.
func Status(a models.MotivationAction, today string) string {
	switch {
	case a.PublishedAt == "":
		return "draft"
	case a.To < today:
		return "finished"
	case a.From > today:
		return "planned"
	}
	return "active"
}

// List is the section «Мотивационные акции».
func (s *Service) List(ctx context.Context) (models.MotivationList, error) {
	actions, stores, err := s.storage.MotivationList(ctx)
	if err != nil {
		return models.MotivationList{}, services.PersonnelError(err)
	}
	today := s.today()
	for i := range actions {
		actions[i].Status = Status(actions[i], today)
	}
	return models.MotivationList{Actions: actions, Stores: stores, Today: today}, nil
}

// Save adds (id 0) or replaces an action. A draft takes only its name and a valid period; a published action (or one
// being published) takes it all: the stores, the products with the pay, the widget and the results. A started action
// keeps its start; an ended one changes only its results (SetResults).
func (s *Service) Save(ctx context.Context, id int64, in models.MotivationSave, user int64) (models.MotivationAction, error) {
	a := in.Action
	a.ID = id
	today := s.today()
	full := in.Publish
	if id != 0 {
		old, err := s.storage.MotivationAction(ctx, id)
		if err != nil {
			return a, services.PersonnelError(err)
		}
		switch Status(old, today) {
		case "finished":
			return a, services.ErrConflict
		case "active":
			if a.From != old.From {
				return a, services.ErrInvalid
			}
		}
		full = full || old.PublishedAt != ""
	}
	if err := validate(&a, full, today); err != nil {
		return a, err
	}
	if err := s.storage.SaveMotivation(ctx, &a, in.Publish, user); err != nil {
		return a, services.PersonnelError(err)
	}
	v, err := s.storage.MotivationAction(ctx, a.ID)
	if err != nil {
		return a, services.PersonnelError(err)
	}
	v.Status = Status(v, today)
	return v, nil
}

// SetResults replaces the results of an action (an ended action too).
func (s *Service) SetResults(ctx context.Context, id int64, r models.MotivationResults, user int64) error {
	old, err := s.storage.MotivationAction(ctx, id)
	if err != nil {
		return services.PersonnelError(err)
	}
	if err = validateResults(&r, old, true); err != nil {
		return err
	}
	return services.PersonnelError(s.storage.SetMotivationResults(ctx, id, r, user))
}

// Delete removes a draft.
func (s *Service) Delete(ctx context.Context, id int64) error {
	return services.PersonnelError(s.storage.DeleteMotivation(ctx, id))
}

// Products finds the products of the catalog by code or name (two characters at least).
func (s *Service) Products(ctx context.Context, q string) ([]models.MotivationProduct, error) {
	q = strings.TrimSpace(q)
	if utf8.RuneCountInString(q) < 2 || utf8.RuneCountInString(q) > 100 {
		return []models.MotivationProduct{}, nil
	}
	v, err := s.storage.MotivationProducts(ctx, q, maxSearch)
	return v, services.PersonnelError(err)
}

// AddFile keeps an uploaded file: a picture (PNG, JPEG, WebP, GIF), a PDF or an HTML page.
func (s *Service) AddFile(ctx context.Context, in models.MotivationFileInput) (models.MotivationFileRef, error) {
	name := strings.TrimSpace(filepath.Base(strings.ReplaceAll(in.Name, `\`, "/")))
	if name == "" || name == "." || name == "/" || len(in.Content) == 0 || len(in.Content) > MaxFileBytes {
		return models.MotivationFileRef{}, services.ErrInvalid
	}
	if utf8.RuneCountInString(name) > maxText {
		name = string([]rune(name)[:maxText])
	}
	kind := FileType(name, in.Content)
	if kind == "" {
		return models.MotivationFileRef{}, services.ErrInvalid
	}
	v, err := s.storage.AddMotivationFile(ctx, models.MotivationFile{Name: name, Type: kind, Content: in.Content})
	return v, services.PersonnelError(err)
}

// FileType is the type of a file by its content (an HTML page — by its name too); "" — not allowed.
func FileType(name string, content []byte) string {
	kind := http.DetectContentType(content)
	switch {
	case kind == "image/png", kind == "image/jpeg", kind == "image/webp", kind == "image/gif", kind == "application/pdf":
		return kind
	case strings.HasPrefix(kind, "text/html"):
		return "text/html"
	case strings.HasPrefix(kind, "text/plain"):
		if ext := strings.ToLower(filepath.Ext(name)); ext == ".html" || ext == ".htm" {
			return "text/html"
		}
	}
	return ""
}

// File is the content of a file.
func (s *Service) File(ctx context.Context, id string) (models.MotivationFile, error) {
	if _, err := uuid.Parse(id); err != nil {
		return models.MotivationFile{}, services.ErrNotFound
	}
	v, err := s.storage.MotivationFile(ctx, id)
	return v, services.PersonnelError(err)
}

// keys of the pay of an action: the ids of its groups, MotivationAll without groups.
func keys(a models.MotivationAction) []string {
	if len(a.Groups) == 0 {
		return []string{models.MotivationAll}
	}
	out := make([]string, len(a.Groups))
	for i, g := range a.Groups {
		out[i] = g.ID
	}
	return out
}

func validDate(v string) bool {
	_, err := time.Parse(time.DateOnly, v)
	return err == nil
}

func text(v *string, limit int) bool {
	*v = strings.TrimSpace(*v)
	return utf8.RuneCountInString(*v) <= limit
}

func validFile(f *models.MotivationFileRef) bool {
	if f == nil {
		return true
	}
	_, err := uuid.Parse(f.ID)
	return err == nil
}

// validate checks an action and puts it in order (trimmed texts, default modes); full — a published action.
func validate(a *models.MotivationAction, full bool, today string) error {
	if !text(&a.Name, maxName) || a.Name == "" || !text(&a.Note, maxNote) || !validDate(a.From) || !validDate(a.To) || a.To < a.From || full && a.To < today {
		return services.ErrInvalid
	}
	// The stores: all, a list or groups (a store in one group at most).
	seen := map[string]bool{}
	store := func(id string) bool {
		if _, err := uuid.Parse(id); err != nil || seen[id] {
			return false
		}
		seen[id] = true
		return true
	}
	if a.Stores == nil {
		a.Stores = []string{}
	}
	switch {
	case len(a.Groups) > 0:
		if a.All || len(a.Stores) > 0 || len(a.Groups) > maxGroups {
			return services.ErrInvalid
		}
		ids := map[string]bool{}
		for i := range a.Groups {
			g := &a.Groups[i]
			if !groupID.MatchString(g.ID) || g.ID == models.MotivationAll || ids[g.ID] || !text(&g.Name, maxGroupName) || full && (g.Name == "" || len(g.Stores) == 0) {
				return services.ErrInvalid
			}
			ids[g.ID] = true
			if g.Stores == nil {
				g.Stores = []string{}
			}
			for _, st := range g.Stores {
				if !store(st) {
					return services.ErrInvalid
				}
			}
		}
	case a.All:
		if len(a.Stores) > 0 {
			return services.ErrInvalid
		}
	default:
		a.Groups = nil
		for _, st := range a.Stores {
			if !store(st) {
				return services.ErrInvalid
			}
		}
		if full && len(a.Stores) == 0 {
			return services.ErrInvalid
		}
	}
	// The products with the pay of every group.
	if len(a.Items) > maxItems || full && len(a.Items) == 0 {
		return services.ErrInvalid
	}
	if a.Items == nil {
		a.Items = []models.MotivationItem{}
	}
	ks := keys(*a)
	allowed := map[string]bool{}
	for _, k := range ks {
		allowed[k] = true
	}
	products := map[string]bool{}
	for i := range a.Items {
		it := &a.Items[i]
		if _, err := uuid.Parse(it.ProductID); err != nil || products[it.ProductID] {
			return services.ErrInvalid
		}
		products[it.ProductID] = true
		if it.Unit != models.MotivationPiece && it.Unit != models.MotivationKilo && it.Unit != models.MotivationPercent {
			return services.ErrInvalid
		}
		if it.Pay == nil {
			it.Pay = map[string]float64{}
		}
		for k, p := range it.Pay {
			if !allowed[k] || math.IsNaN(p) || p < 0 || p > maxPay || it.Unit == models.MotivationPercent && p > 100 {
				return services.ErrInvalid
			}
			it.Pay[k] = math.Round(p*100) / 100
		}
		if full {
			for _, k := range ks {
				p := it.Pay[k]
				if p <= 0 || it.Unit == models.MotivationPercent && p > maxPercent {
					return services.ErrInvalid
				}
			}
		}
	}
	// The widget.
	w := &a.Widget
	if !text(&w.Name, maxWidget) || !text(&w.Sub, maxSub) || w.Background != "" && !color.MatchString(w.Background) || !validFile(w.Image) || !validFile(w.DetailsFile) {
		return services.ErrInvalid
	}
	if w.Details == "" {
		w.Details = "list"
	}
	if w.Details != "list" && w.Details != "file" {
		return services.ErrInvalid
	}
	if w.Details == "list" {
		w.DetailsFile = nil
	}
	if w.From != "" && !validDate(w.From) || w.To != "" && !validDate(w.To) {
		return services.ErrInvalid
	}
	if full && (w.From == "" || w.To == "" || w.To < w.From || w.From > a.To || w.To < a.From || w.Details == "file" && w.DetailsFile == nil || !w.Show.Name && !w.Show.Pay && w.Image == nil) {
		return services.ErrInvalid
	}
	return validateResults(&a.Results, *a, full)
}

// validateResults checks the results of the action a; full — they are to be shown (their dates are needed).
func validateResults(r *models.MotivationResults, a models.MotivationAction, full bool) error {
	if r.Mode == "" {
		r.Mode = "template"
	}
	if r.Template == "" {
		r.Template = "podium"
	}
	if r.Scope == "" || len(a.Groups) == 0 {
		r.Scope = "all"
	}
	if r.Mode != "template" && r.Mode != "file" || r.Template != "podium" && r.Template != "top" || r.Scope != "all" && r.Scope != "groups" {
		return services.ErrInvalid
	}
	if r.From != "" && !validDate(r.From) || r.To != "" && !validDate(r.To) || r.From != "" && r.To != "" && r.To < r.From {
		return services.ErrInvalid
	}
	if full && (r.From == "" || r.To == "" || r.From < a.From) {
		return services.ErrInvalid
	}
	allowed := map[string]bool{models.MotivationAll: true}
	if r.Scope == "groups" {
		allowed = map[string]bool{}
		for _, k := range keys(a) {
			allowed[k] = true
		}
	}
	if r.Files == nil {
		r.Files = map[string]*models.MotivationFileRef{}
	}
	for k, f := range r.Files {
		if f == nil {
			delete(r.Files, k)
			continue
		}
		if !allowed[k] || !validFile(f) {
			return services.ErrInvalid
		}
	}
	if r.Data == nil {
		r.Data = map[string]models.MotivationResultData{}
	}
	for k, d := range r.Data {
		if !allowed[k] || len(d.Rows) == 0 || len(d.Rows) > maxRows || !text(&d.File, maxText) || !text(&d.User, maxText) || !text(&d.At, 40) {
			return services.ErrInvalid
		}
		for i := range d.Rows {
			row := &d.Rows[i]
			if !text(&row.Seller, 100) || row.Seller == "" || !text(&row.Store, 100) || math.IsNaN(row.Sum) || math.IsNaN(row.Earn) || math.Abs(row.Sum) > 1e10 || math.Abs(row.Earn) > 1e10 {
				return services.ErrInvalid
			}
		}
		r.Data[k] = d
	}
	return nil
}

// group of the store in the action: the key of its pay and the name of its group; ok false — not in the action.
func group(a models.MotivationAction, store string) (string, string, bool) {
	if len(a.Groups) > 0 {
		for _, g := range a.Groups {
			for _, s := range g.Stores {
				if s == store {
					return g.ID, g.Name, true
				}
			}
		}
		return "", "", false
	}
	if a.All {
		return models.MotivationAll, "", true
	}
	for _, s := range a.Stores {
		if s == store {
			return models.MotivationAll, "", true
		}
	}
	return "", "", false
}

// Store is the widget of a store today: the published actions of the store shown on the widget (the conditions,
// before the start too) or with their results (after the end, or out of the dates of the widget). seller: the name
// of the current seller for «Мой результат» (the receipts of the store with this cashier).
func (s *Service) Store(ctx context.Context, store, seller string) (models.MotivationCards, error) {
	if _, err := uuid.Parse(store); err != nil {
		return models.MotivationCards{}, services.ErrInvalid
	}
	seller = strings.TrimSpace(seller)
	if utf8.RuneCountInString(seller) > maxText {
		return models.MotivationCards{}, services.ErrInvalid
	}
	ok, err := s.storage.MotivationStoreExists(ctx, store)
	if err != nil {
		return models.MotivationCards{}, err
	}
	if !ok {
		return models.MotivationCards{}, services.ErrNotFound
	}
	today := s.today()
	actions, err := s.storage.MotivationStoreActions(ctx, today)
	if err != nil {
		return models.MotivationCards{}, services.PersonnelError(err)
	}
	out := models.MotivationCards{Today: today, Cards: []models.MotivationCard{}}
	for _, a := range actions {
		key, name, in := group(a, store)
		if !in {
			continue
		}
		w, r := a.Widget, a.Results
		resKey := models.MotivationAll
		if r.Scope == "groups" {
			resKey = key
		}
		ready := r.Mode == "file" && r.Files[resKey] != nil || r.Mode != "file" && len(r.Data[resKey].Rows) > 0
		resOn := ready && r.From != "" && r.From <= today && today <= r.To
		widgetOn := w.From != "" && w.From <= today && today <= w.To
		state := ""
		switch {
		case resOn && today > a.To:
			state = "results"
		case widgetOn:
			state = "run"
		case resOn:
			state = "results"
		default:
			continue
		}
		c := models.MotivationCard{ID: a.ID, Name: w.Name, Title: a.Name, From: a.From, To: a.To, Note: a.Note, Sub: w.Sub, Image: w.Image, Background: w.Background,
			Show: w.Show, Details: w.Details, Group: name, Items: []models.MotivationCardItem{}, State: state}
		if c.Name == "" {
			c.Name = a.Name
		}
		if w.Details == "file" {
			c.DetailsFile = w.DetailsFile
		}
		for _, it := range a.Items {
			if p := it.Pay[key]; p > 0 {
				c.Items = append(c.Items, models.MotivationCardItem{Code: it.Code, Name: it.Name, Unit: it.Unit, Pay: p})
			}
		}
		if w.Show.My && seller != "" && today >= a.From {
			to := a.To
			if today < to {
				to = today
			}
			mine, err := s.storage.MotivationMine(ctx, store, a.From, to, seller, a.Items, key)
			if err != nil {
				return models.MotivationCards{}, err
			}
			mine.Sum, mine.Earn = math.Round(mine.Sum), math.Round(mine.Earn)
			c.Mine = &mine
		}
		if state == "results" {
			res := &models.MotivationCardResults{Mode: r.Mode, Template: r.Template, Rows: []models.MotivationResultRow{}}
			if r.Mode == "file" {
				res.File = r.Files[resKey]
			} else {
				res.Rows = append(res.Rows, r.Data[resKey].Rows...)
				sort.SliceStable(res.Rows, func(i, j int) bool {
					if res.Rows[i].Earn != res.Rows[j].Earn {
						return res.Rows[i].Earn > res.Rows[j].Earn
					}
					return res.Rows[i].Sum > res.Rows[j].Sum
				})
			}
			c.Results = res
		}
		out.Cards = append(out.Cards, c)
	}
	return out, nil
}
