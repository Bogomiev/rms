// Package schedule is «Графики и табели» of «АРМ ТУ»: who is to work in the stores (the rules of the sellers and the days
// changed by hand) and who did (the marks of the badges and the days corrected by hand).
package schedule

import (
	"context"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type Storage interface {
	Schedule(ctx context.Context, from, to string) (models.Schedule, error)
	SaveShifts(ctx context.Context, list []models.WorkShift, user int64, tz string) error
	SavePersonSchedule(ctx context.Context, id int64, in models.SchedulePersonInput, today string) error
	SaveTimesheetDay(ctx context.Context, v models.TimesheetDay, user int64, tz string) error
	DeleteTimesheetDay(ctx context.Context, executor int64, day string) error
	SaveTimesheetExports(ctx context.Context, in models.TimesheetExportInput, user int64, tz string) error
}

// People makes the executors: a seller added here gets a badge as in «Исполнители».
type People interface {
	Add(context.Context, models.ExecutorInput) (models.ExecutorCreated, error)
}

const (
	// maxDays is the longest period: the weeks around a month.
	maxDays    = 70
	maxShifts  = 100
	maxStores  = 1000
	maxComment = 500
	maxSig     = 100
	// farDays is how far from today a schedule may be set.
	farDays = 400
)

var (
	absences = map[string]bool{"": true, "vacation": true, "sick": true, "trip": true}
	codes    = map[string]bool{"Я": true, "В": true, "ОТ": true, "Б": true, "К": true, "ДО": true, "ПР": true, "НН": true}
)

type Service struct {
	storage  Storage
	people   People
	timezone string
	clock    func() time.Time
}

func New(s Storage, people People, timezone string) *Service {
	return &Service{storage: s, people: people, timezone: timezone, clock: time.Now}
}

// WithClock replaces the clock (the tests).
func (s *Service) WithClock(clock func() time.Time) *Service {
	s.clock = clock
	return s
}

func (s *Service) now() time.Time {
	now := s.clock()
	if loc, err := time.LoadLocation(s.timezone); err == nil {
		now = now.In(loc)
	}
	return now
}
func (s *Service) today() string { return s.now().Format(time.DateOnly) }

func isDay(v string) (time.Time, bool) {
	t, err := time.Parse(time.DateOnly, v)
	return t, err == nil
}

// near tells whether the day is within farDays of today.
func (s *Service) near(day string) bool {
	d, ok := isDay(day)
	now, _ := isDay(s.today())
	return ok && math.Abs(d.Sub(now).Hours()) <= farDays*24
}
func isStore(v *string) bool {
	id, err := uuid.Parse(*v)
	*v = id.String()
	return err == nil && id != uuid.Nil
}

// Period is the schedule and the marks of the days from..to.
func (s *Service) Period(ctx context.Context, from, to string) (models.Schedule, error) {
	a, ok1 := isDay(from)
	b, ok2 := isDay(to)
	if !ok1 || !ok2 || b.Before(a) || b.Sub(a) >= maxDays*24*time.Hour {
		return models.Schedule{}, services.ErrInvalid
	}
	out, err := s.storage.Schedule(ctx, from, to)
	out.Now = s.now().Format("2006-01-02T15:04")
	return out, services.PersonnelError(err)
}

// SetShifts keeps the days changed by hand.
func (s *Service) SetShifts(ctx context.Context, list []models.WorkShift, user int64) error {
	if user <= 0 || len(list) == 0 || len(list) > maxShifts {
		return services.ErrInvalid
	}
	for i := range list {
		v := &list[i]
		if v.ExecutorID <= 0 || !s.near(v.Day) || !absences[v.Absence] || v.StoreID != "" && (v.Absence != "" || !isStore(&v.StoreID)) {
			return services.ErrInvalid
		}
	}
	return services.PersonnelError(s.storage.SaveShifts(ctx, list, user, s.timezone))
}

func (s *Service) validPerson(in *models.SchedulePersonInput) bool {
	in.Post, in.Phone = strings.TrimSpace(in.Post), strings.TrimSpace(in.Phone)
	switch in.Rule {
	case "man":
		in.RuleFrom = ""
	case "c", "wd":
		if !s.near(in.RuleFrom) {
			return false
		}
	default:
		return false
	}
	if in.ShiftFrom != "" || in.ShiftTo != "" {
		a, e1 := time.Parse("15:04", in.ShiftFrom)
		b, e2 := time.Parse("15:04", in.ShiftTo)
		if e1 != nil || e2 != nil || !a.Before(b) {
			return false
		}
	}
	return utf8.RuneCountInString(in.Post) <= 100 && utf8.RuneCountInString(in.Phone) <= 40
}

// AddPerson makes a seller of a store with the schedule; the badge is printed in «Исполнители».
func (s *Service) AddPerson(ctx context.Context, in models.SchedulePersonInput) (int64, error) {
	if !s.validPerson(&in) || len(strings.Fields(in.Name)) < 2 {
		return 0, services.ErrInvalid
	}
	made, err := s.people.Add(ctx, models.ExecutorInput{Type: models.ExecutorSellerType, Name: in.Name, StoreID: in.StoreID, Post: in.Post, Phone: in.Phone})
	if err != nil {
		return 0, err
	}
	return made.ID, services.PersonnelError(s.storage.SavePersonSchedule(ctx, made.ID, in, s.today()))
}

// SavePerson changes the post, the phone and the schedule of a seller.
func (s *Service) SavePerson(ctx context.Context, id int64, in models.SchedulePersonInput) error {
	if id <= 0 || !s.validPerson(&in) {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.SavePersonSchedule(ctx, id, in, s.today()))
}

// past tells whether the day has ended: today and the days to come have no timesheet yet.
func (s *Service) past(day string) bool { return s.near(day) && day < s.today() }

// SetDay corrects a day of the timesheet or confirms it: hours are of the days worked, an unexplained absence is explained.
func (s *Service) SetDay(ctx context.Context, v models.TimesheetDay, user int64) error {
	v.Comment = strings.TrimSpace(v.Comment)
	if v.Code != "Я" {
		v.Hours = 0
	}
	if user <= 0 || v.ExecutorID <= 0 || !s.past(v.Day) || !codes[v.Code] || utf8.RuneCountInString(v.Comment) > maxComment ||
		v.Code == "Я" && !(v.Hours > 0 && v.Hours <= 24) || v.Code == "НН" && v.Comment == "" {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.SaveTimesheetDay(ctx, v, user, s.timezone))
}

// ResetDay returns a day of the timesheet to the marks.
func (s *Service) ResetDay(ctx context.Context, executor int64, day string) error {
	if _, ok := isDay(day); executor <= 0 || !ok {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.DeleteTimesheetDay(ctx, executor, day))
}

// Export marks the timesheets of a period that has ended as handed over.
func (s *Service) Export(ctx context.Context, in models.TimesheetExportInput, user int64) error {
	if _, ok := isDay(in.From); user <= 0 || !ok || !s.past(in.To) || in.From > in.To || len(in.Stores) == 0 || len(in.Stores) > maxStores {
		return services.ErrInvalid
	}
	for i := range in.Stores {
		if v := &in.Stores[i]; !isStore(&v.StoreID) || v.Sig == "" || len(v.Sig) > maxSig {
			return services.ErrInvalid
		}
	}
	return services.PersonnelError(s.storage.SaveTimesheetExports(ctx, in, user, s.timezone))
}
