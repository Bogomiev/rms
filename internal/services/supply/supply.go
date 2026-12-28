// Package supply is «Хозснабжение»: the stationery and household goods the stores order from the central office. The
// office keeps the positions, the schedule and the requests; a store fills and receives its requests; a picker of the
// warehouse gathers them. The rules of a request are in requests.go.
package supply

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type Storage interface {
	EnsureSupplies(ctx context.Context, today, now, until string) (int64, error)
	SupplyCatalog(context.Context) (models.SupplyCatalog, error)
	SupplyGroups(context.Context) ([]models.SupplyGroup, []models.SupplyStore, error)
	SaveSupplyCategory(ctx context.Context, id int64, name, icon string) (int64, error)
	MoveSupplyCategory(ctx context.Context, id int64, by int) error
	DeleteSupplyCategory(context.Context, int64) error
	SaveSupplyItem(context.Context, int64, models.SupplyItemInput) (int64, error)
	PatchSupplyItem(context.Context, int64, func(models.SupplyItem) (models.SupplyItem, error)) error
	DeleteSupplyItem(context.Context, int64) error
	SupplyPhoto(context.Context, int64) (models.SupplyPhoto, error)
	SaveSupplyGroup(ctx context.Context, id int64, in models.SupplyGroupInput, today string) (int64, error)
	DeleteSupplyGroup(context.Context, int64) error
	RestoreSupplyDay(ctx context.Context, group int64, day string) error
	SupplyWindows(ctx context.Context, from, to string) ([]models.SupplyWindow, error)
	AddSupplyWindows(context.Context, []models.SupplyWindow) (int, error)
	SaveSupplyWindow(context.Context, models.SupplyWindow) error
	DeleteSupplyWindow(context.Context, int64) error
	SupplyRequests(ctx context.Context, f models.SupplyFilter, today string) ([]models.SupplyRequest, error)
	SupplyFirstDay(context.Context) (string, error)
	SupplyPrevious(ctx context.Context, store, before string) (*models.SupplyPrevious, error)
	AddSupplyRequest(context.Context, models.SupplyRequest) (int64, error)
	UpdateSupplyRequests(ctx context.Context, ids []int64, today string, change func(*models.SupplyRequest, models.SupplyCatalog) error) error
	DeleteSupplyRequest(context.Context, int64) error
	UserName(context.Context, int64) (string, error)
	PickerName(context.Context, int64) (string, error)
	PickerByBadge(context.Context, string) (models.SupplyPickerFound, error)
}

type Service struct {
	storage  Storage
	timezone string
	clock    func() time.Time
}

func New(s Storage, timezone string) *Service {
	return &Service{storage: s, timezone: timezone, clock: time.Now}
}

// WithClock replaces the clock (the tests run the days of the schedule).
func (s *Service) WithClock(clock func() time.Time) *Service {
	s.clock = clock
	return s
}

const (
	maxCategory = 40
	maxGroup    = 40
	maxItem     = 80
	maxUnit     = 8
	maxNote     = 120
	maxPack     = 100_000
	maxQuantity = 1_000_000
	maxReason   = 300
	maxComment  = 1000
	maxRepeat   = 11
	maxIDs      = 500
	// MaxPhotoBytes is the largest photo of a position (the site makes a square of 160 pixels).
	MaxPhotoBytes = 256 << 10
	// horizon is how far ahead the windows of the weekly schedule are made.
	horizon = 90
	// keepReceived is how many days a store sees a received request after its day.
	keepReceived = 2
	// scheduleMonths are shown at once; the schedule opens at most scheduleAhead months ahead.
	scheduleMonths = 4
	scheduleAhead  = 24
)

var icons = []string{"pen", "paper", "spray", "broom", "roll", "wear", "box"}

func (s *Service) now() time.Time {
	now := s.clock()
	if loc, err := time.LoadLocation(s.timezone); err == nil {
		now = now.In(loc)
	}
	return now
}

// moment is the day and the time of a change, both of the timezone of the network.
type moment struct{ today, stamp string }

func (s *Service) moment() moment {
	now := s.now()
	return moment{now.Format(time.DateOnly), now.Format("2006-01-02T15:04:05")}
}

func day(v string) (time.Time, bool) {
	t, err := time.Parse(time.DateOnly, v)
	return t, err == nil
}
func addDays(v string, n int) string {
	t, _ := day(v)
	return t.AddDate(0, 0, n).Format(time.DateOnly)
}

// addMonths keeps the day of the month (the last one of a shorter month).
func addMonths(v string, n int) string {
	t, _ := day(v)
	first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, n, 0)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(t.Day(), last)-1).Format(time.DateOnly)
}
func daysBetween(from, to string) int {
	a, _ := day(from)
	b, _ := day(to)
	return int(b.Sub(a).Hours() / 24)
}

func text(v *string, limit int, required bool) bool {
	*v = strings.TrimSpace(*v)
	return utf8.RuneCountInString(*v) <= limit && (!required || *v != "")
}

// Ensure makes the windows of the weekly schedule and the requests of the windows open today: the job and every change
// of the schedule. A repeated call adds nothing.
func (s *Service) Ensure(ctx context.Context) (int64, error) { return s.ensure(ctx, "") }
func (s *Service) ensure(ctx context.Context, until string) (int64, error) {
	m := s.moment()
	return s.storage.EnsureSupplies(ctx, m.today, m.stamp, max(until, addDays(m.today, horizon)))
}

// ensured runs a change of the schedule and then Ensure.
func (s *Service) ensured(ctx context.Context, err error) error {
	if err != nil {
		return services.PersonnelError(err)
	}
	_, err = s.ensure(ctx, "")
	return services.PersonnelError(err)
}

// Setup is the positions, the groups and the stores for the screens of the office.
func (s *Service) Setup(ctx context.Context) (models.SupplySetup, error) {
	catalog, err := s.storage.SupplyCatalog(ctx)
	if err != nil {
		return models.SupplySetup{}, services.PersonnelError(err)
	}
	groups, stores, err := s.storage.SupplyGroups(ctx)
	return models.SupplySetup{Today: s.moment().today, SupplyCatalog: catalog, Groups: groups, Stores: stores}, services.PersonnelError(err)
}

func (s *Service) SaveCategory(ctx context.Context, id int64, name, icon string) (int64, error) {
	if !text(&name, maxCategory, true) || !slices.Contains(icons, icon) {
		return 0, services.ErrInvalid
	}
	id, err := s.storage.SaveSupplyCategory(ctx, id, name, icon)
	return id, services.PersonnelError(err)
}

// MoveCategory moves a category up (-1) or down (1).
func (s *Service) MoveCategory(ctx context.Context, id int64, by int) error {
	if by != 1 && by != -1 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.MoveSupplyCategory(ctx, id, by))
}
func (s *Service) DeleteCategory(ctx context.Context, id int64) error {
	return services.PersonnelError(s.storage.DeleteSupplyCategory(ctx, id))
}

func (s *Service) SaveItem(ctx context.Context, id int64, in models.SupplyItemInput) (int64, error) {
	if !text(&in.Name, maxItem, true) || !text(&in.Unit, maxUnit, true) || !text(&in.Note, maxNote, false) || in.CategoryID <= 0 ||
		in.Pack < 1 || in.Pack > maxPack || in.Max < 0 || in.Max > maxQuantity || in.Max > 0 && in.Max < in.Pack {
		return 0, services.ErrInvalid
	}
	if in.Photo != nil && len(*in.Photo) > 0 {
		in.PhotoType = http.DetectContentType(*in.Photo)
		if len(*in.Photo) > MaxPhotoBytes || !slices.Contains([]string{"image/jpeg", "image/png", "image/webp"}, in.PhotoType) {
			return 0, services.ErrInvalid
		}
	}
	id, err := s.storage.SaveSupplyItem(ctx, id, in)
	return id, services.PersonnelError(err)
}

// PatchItem changes the switches of a position or its quantity in the typical set (rounded up to the packs).
func (s *Service) PatchItem(ctx context.Context, id int64, in models.SupplyItemPatch) error {
	if in.Kit != nil && (*in.Kit < 0 || *in.Kit > maxQuantity) {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.PatchSupplyItem(ctx, id, func(v models.SupplyItem) (models.SupplyItem, error) {
		if in.RestRequired != nil {
			v.RestRequired = *in.RestRequired
		}
		if in.Active != nil {
			v.Active = *in.Active
		}
		if in.Kit != nil {
			v.Kit = Quantity(v, *in.Kit, true)
		}
		return v, nil
	}))
}
func (s *Service) DeleteItem(ctx context.Context, id int64) error {
	return services.PersonnelError(s.storage.DeleteSupplyItem(ctx, id))
}
func (s *Service) Photo(ctx context.Context, id int64) (models.SupplyPhoto, error) {
	v, err := s.storage.SupplyPhoto(ctx, id)
	return v, services.PersonnelError(err)
}

// SaveGroup adds or changes a group: a changed order of the requests drops the windows after today, the weekly ones are
// made again; the stores of the group leave their former groups.
func (s *Service) SaveGroup(ctx context.Context, id int64, in models.SupplyGroupInput) (int64, error) {
	if !text(&in.Name, maxGroup, true) || in.OrderDay < 1 || in.OrderDay > 7 || in.DeliveryDay < 0 || in.DeliveryDay > 7 {
		return 0, services.ErrInvalid
	}
	seen := map[string]bool{}
	for i, v := range in.Stores {
		store, err := uuid.Parse(v)
		if err != nil || seen[store.String()] {
			return 0, services.ErrInvalid
		}
		in.Stores[i] = store.String()
		seen[store.String()] = true
	}
	id, err := s.storage.SaveSupplyGroup(ctx, id, in, s.moment().today)
	return id, s.ensured(ctx, err)
}
func (s *Service) DeleteGroup(ctx context.Context, id int64) error {
	return services.PersonnelError(s.storage.DeleteSupplyGroup(ctx, id))
}

// RestoreDay returns a cancelled day of the weekly schedule while it has not passed.
func (s *Service) RestoreDay(ctx context.Context, group int64, v string) error {
	if _, ok := day(v); !ok || v < s.moment().today {
		return services.ErrInvalid
	}
	if err := s.storage.RestoreSupplyDay(ctx, group, v); err != nil {
		return services.PersonnelError(err)
	}
	_, err := s.ensure(ctx, v)
	return services.PersonnelError(err)
}

// Schedule is the windows of four months from the month YYYY-MM.
func (s *Service) Schedule(ctx context.Context, month string) (models.SupplySchedule, error) {
	today := s.moment().today
	from := month + "-01"
	if _, ok := day(from); !ok || from > addMonths(today[:8]+"01", scheduleAhead) {
		return models.SupplySchedule{}, services.ErrInvalid
	}
	to := addDays(addMonths(from, scheduleMonths), -1)
	if to > today {
		if _, err := s.ensure(ctx, to); err != nil {
			return models.SupplySchedule{}, services.PersonnelError(err)
		}
	}
	v, err := s.storage.SupplyWindows(ctx, from, to)
	return models.SupplySchedule{Today: today, Windows: v}, services.PersonnelError(err)
}

func validWindow(w models.SupplyWindow) bool {
	_, from := day(w.From)
	_, to := day(w.To)
	_, deliver := day(w.Deliver)
	return from && to && w.To >= w.From && daysBetween(w.From, w.To) <= 31 && (w.Deliver == "" || deliver && w.Deliver > w.To)
}

// SaveWindow sets the dates of a monthly window (id 0 — a new one, repeated for the next months when asked; the months
// already set are left, their number is returned) or moves a window made before.
func (s *Service) SaveWindow(ctx context.Context, id int64, in models.SupplyWindowInput) (int, error) {
	w := models.SupplyWindow{ID: id, GroupID: in.GroupID, From: in.From, To: in.To, Deliver: in.Deliver}
	if !validWindow(w) || in.Repeat < 0 || in.Repeat > maxRepeat {
		return 0, services.ErrInvalid
	}
	if id != 0 {
		return 0, s.ensured(ctx, s.storage.SaveSupplyWindow(ctx, w))
	}
	if w.GroupID <= 0 || w.To < s.moment().today {
		return 0, services.ErrInvalid
	}
	list := make([]models.SupplyWindow, 0, in.Repeat+1)
	for i := 0; i <= in.Repeat; i++ {
		v := models.SupplyWindow{GroupID: w.GroupID, From: addMonths(w.From, i)}
		v.To = addDays(v.From, daysBetween(w.From, w.To))
		if w.Deliver != "" {
			v.Deliver = addDays(v.From, daysBetween(w.From, w.Deliver))
		}
		list = append(list, v)
	}
	added, err := s.storage.AddSupplyWindows(ctx, list)
	return len(list) - added, s.ensured(ctx, err)
}

// DeleteWindow removes a window no store has filled a request of; a day of the weekly schedule stays cancelled.
func (s *Service) DeleteWindow(ctx context.Context, id int64) error {
	return services.PersonnelError(s.storage.DeleteSupplyWindow(ctx, id))
}
