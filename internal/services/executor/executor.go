// Package executor is «Исполнители» of the administration: the people who work in the stores and at the warehouse with their
// badges (people.go), and what the sellers, the pickers and the technicians did for a period.
package executor

import (
	"context"
	"math"
	"time"

	"rms/internal/domain/models"
	"rms/internal/services"
	"rms/internal/services/equipmentrequest"
)

type Storage interface {
	ExecutorSellers(ctx context.Context, from, to string) ([]models.ExecutorSeller, error)
	ExecutorPickers(ctx context.Context, from, to string) ([]models.ExecutorPicker, error)
	Technicians(ctx context.Context, user int64) ([]models.Technician, error)
	SaveTechnician(context.Context, int64, models.TechnicianInput) error
	EquipmentRequests(context.Context, models.EquipmentFilter) ([]models.EquipmentRequest, error)
	Regions(context.Context) ([]models.Region, error)
	PositionFor(ctx context.Context, code, app string) (int64, error)
	PickerNamed(ctx context.Context, name string, but int64) (bool, error)
	ExecutorPeople(ctx context.Context, id int64, tz string) ([]models.Executor, error)
	ExecutorChoices(context.Context) ([]models.ExecutorStore, []models.ExecutorUser, error)
	AddExecutor(ctx context.Context, in models.ExecutorInput, badge, today string) (int64, error)
	SaveExecutor(ctx context.Context, id int64, in models.ExecutorInput, today string) error
	DeleteExecutor(context.Context, int64) error
	TechnicianBusy(ctx context.Context, user int64) (bool, error)
	SetBadge(ctx context.Context, id int64, badge, today string) error
	BadgesPrinted(ctx context.Context, ids []int64, today string) error
	EnsureSeller(ctx context.Context, in models.OneCSeller, store, badge string) (bool, error)
	AdminSeller(ctx context.Context, user int64) (models.OneCSeller, error)
	SellerByBadge(ctx context.Context, badge string) (seller models.OneCSeller, blocked, own, reissued bool, err error)
}

// Users keeps the users: a technician is a user with a position of its own.
type Users interface {
	AddUser(context.Context, models.UserInput) (int64, error)
	DeleteUser(context.Context, int64) error
}

// maxDays is the longest period.
const maxDays = 366

type Service struct {
	storage  Storage
	users    Users
	timezone string
	clock    func() time.Time
}

func New(s Storage, users Users, timezone string) *Service {
	return &Service{storage: s, users: users, timezone: timezone, clock: time.Now}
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

// List is what the executors did for the days from..to ("" — the current month till today).
func (s *Service) List(ctx context.Context, from, to string) (models.Executors, error) {
	now := s.now()
	out := models.Executors{Today: now.Format(time.DateOnly), From: from, To: to, Technicians: []models.ExecutorTechnician{}}
	if to == "" {
		out.To = out.Today
	}
	if from == "" {
		out.From = out.To[:min(8, len(out.To))] + "01"
	}
	a, e1 := time.Parse(time.DateOnly, out.From)
	b, e2 := time.Parse(time.DateOnly, out.To)
	if e1 != nil || e2 != nil || b.Before(a) || b.Sub(a) > maxDays*24*time.Hour {
		return out, services.ErrInvalid
	}
	var err error
	if out.Sellers, err = s.storage.ExecutorSellers(ctx, out.From, out.To); err != nil {
		return out, services.PersonnelError(err)
	}
	if out.Pickers, err = s.storage.ExecutorPickers(ctx, out.From, out.To); err != nil {
		return out, services.PersonnelError(err)
	}
	technicians, err := s.storage.Technicians(ctx, 0)
	if err != nil {
		return out, services.PersonnelError(err)
	}
	requests, err := s.storage.EquipmentRequests(ctx, models.EquipmentFilter{ClosedFrom: out.From})
	if err != nil {
		return out, services.PersonnelError(err)
	}
	stamp := now.Format("2006-01-02T15:04:05")
	for _, t := range technicians {
		out.Technicians = append(out.Technicians, results(t, requests, out.To, stamp))
	}
	out.Regions, err = s.storage.Regions(ctx)
	return out, services.PersonnelError(err)
}

func results(t models.Technician, requests []models.EquipmentRequest, to, now string) models.ExecutorTechnician {
	v := models.ExecutorTechnician{Technician: t}
	hours := 0.0
	for _, q := range requests {
		if q.TechnicianID == nil || *q.TechnicianID != t.ID {
			continue
		}
		if q.Status != models.EquipmentDone {
			if q.Status == models.EquipmentExt {
				v.Ext++
			} else {
				v.Work++
			}
			if equipmentrequest.Late(q, now) {
				v.Late++
			}
			continue
		}
		if q.ClosedAt[:10] > to {
			continue
		}
		v.Closed++
		v.Last = max(v.Last, q.ClosedAt[:10])
		a, _ := time.Parse("2006-01-02T15:04:05", q.OpenedAt)
		b, _ := time.Parse("2006-01-02T15:04:05", q.ClosedAt)
		hours += b.Sub(a).Hours()
	}
	if v.Closed > 0 {
		mean := math.Round(hours/float64(v.Closed)*10) / 10
		v.Hours = &mean
	}
	return v
}
