// Package executor is «Исполнители» of the administration: what the sellers, the pickers and the technicians did for a period,
// and the pickers and the technicians themselves: the sellers come from 1C, these are kept here as users with a badge or
// with a phone and regions.
package executor

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"rms/internal/domain/models"
	"rms/internal/lib/pinbox"
	"rms/internal/lib/validation"
	"rms/internal/services"
	"rms/internal/services/equipmentrequest"
	"rms/internal/storage"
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
	SavePicker(context.Context, int64, models.PickerInput) error
}

// Users keeps the users: a picker and a technician are users with a position of their own.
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

// List is the executors for the days from..to ("" — the current month till today).
func (s *Service) List(ctx context.Context, from, to string) (models.Executors, error) {
	now := s.clock()
	if loc, err := time.LoadLocation(s.timezone); err == nil {
		now = now.In(loc)
	}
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

// create makes the user of a new executor with a random token and PIN; the position is the one with the code or another that
// opens the application (none — a conflict: the administration removed it).
func (s *Service) create(ctx context.Context, name, badge, position, app string) (models.ExecutorCreated, error) {
	var out models.ExecutorCreated
	id, err := s.storage.PositionFor(ctx, position, app)
	if errors.Is(err, storage.ErrNotFound) {
		return out, services.ErrConflict
	}
	if err != nil {
		return out, services.PersonnelError(err)
	}
	if out.UserToken, err = pinbox.NewToken(); err != nil {
		return out, err
	}
	if out.PIN, err = pinbox.NewPIN(validation.PINLength); err != nil {
		return out, err
	}
	out.ID, err = s.users.AddUser(ctx, models.UserInput{Name: name, UserToken: out.UserToken, Password: out.PIN, Position: &id, Badge: badge})
	return out, err
}

func validPicker(in *models.PickerInput) bool {
	in.Name, in.Badge = strings.TrimSpace(in.Name), strings.TrimSpace(in.Badge)
	return services.ValidName(in.Name) && in.Badge != "" && utf8.RuneCountInString(in.Badge) <= 64
}

// freeName: the requests gathered are known by the name, so two pickers do not share it.
func (s *Service) freeName(ctx context.Context, name string, but int64) error {
	taken, err := s.storage.PickerNamed(ctx, name, but)
	if err == nil && taken {
		return services.ErrConflict
	}
	return services.PersonnelError(err)
}

// AddPicker makes a picker of the warehouse; the badge of another user or the name of another picker is a conflict.
func (s *Service) AddPicker(ctx context.Context, in models.PickerInput) (models.ExecutorCreated, error) {
	if !validPicker(&in) {
		return models.ExecutorCreated{}, services.ErrInvalid
	}
	if err := s.freeName(ctx, in.Name, 0); err != nil {
		return models.ExecutorCreated{}, err
	}
	return s.create(ctx, in.Name, in.Badge, "supplies-picker", models.AppSuppliesPicking)
}

// SavePicker keeps the name and the badge of a picker.
func (s *Service) SavePicker(ctx context.Context, id int64, in models.PickerInput) error {
	if id <= 0 || !validPicker(&in) {
		return services.ErrInvalid
	}
	if err := s.freeName(ctx, in.Name, id); err != nil {
		return err
	}
	return services.PersonnelError(s.storage.SavePicker(ctx, id, in))
}

func validTechnician(in *models.TechnicianInput) bool {
	in.Name, in.Phone = strings.TrimSpace(in.Name), strings.TrimSpace(in.Phone)
	return (in.Name == "" || services.ValidName(in.Name)) && utf8.RuneCountInString(in.Phone) <= 40 && len(in.RegionIDs) <= 200
}

// AddTechnician makes a technician with the phone and the regions.
func (s *Service) AddTechnician(ctx context.Context, in models.TechnicianInput) (models.ExecutorCreated, error) {
	if !validTechnician(&in) || in.Name == "" {
		return models.ExecutorCreated{}, services.ErrInvalid
	}
	out, err := s.create(ctx, in.Name, "", "technician", models.AppEquipmentService)
	if err != nil {
		return models.ExecutorCreated{}, err
	}
	if err = s.storage.SaveTechnician(ctx, out.ID, in); err != nil {
		// An unknown region: no user without what was asked for.
		return models.ExecutorCreated{}, errors.Join(services.PersonnelError(err), s.users.DeleteUser(ctx, out.ID))
	}
	return out, nil
}

// SaveTechnician keeps the name, the phone and the regions of a technician.
func (s *Service) SaveTechnician(ctx context.Context, user int64, in models.TechnicianInput) error {
	if user <= 0 || !validTechnician(&in) {
		return services.ErrInvalid
	}
	list, err := s.storage.Technicians(ctx, user)
	if err != nil {
		return services.PersonnelError(err)
	}
	if len(list) == 0 {
		return services.ErrNotFound
	}
	return services.PersonnelError(s.storage.SaveTechnician(ctx, user, in))
}
