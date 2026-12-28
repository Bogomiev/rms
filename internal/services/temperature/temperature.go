// Package temperature is «Журналы температур»: the stores measure their cooled equipment in the morning and in the evening
// and control the units out of their mode, the office sees who has handed the checks in and what is out of order. The rules
// of the day and of a unit are in rules.go.
package temperature

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/services"
	"rms/internal/services/equipmentrequest"
)

type Storage interface {
	TemperatureStores(ctx context.Context, day, store string) ([]models.TemperatureStore, error)
	TemperatureUnits(ctx context.Context, store string, unit int64) ([]models.TemperatureUnit, error)
	TemperatureChecks(ctx context.Context, day, store string) ([]models.TemperatureCheck, error)
	TemperatureReadings(ctx context.Context, from, to, store string, unit int64) ([]models.TemperatureReading, error)
	TemperatureProblems(ctx context.Context, store string) ([]models.TemperatureReading, error)
	TemperatureStarted(context.Context) (string, error)
	SaveTemperatureCheck(ctx context.Context, c models.TemperatureCheck, fix bool) error
	EquipmentRequests(context.Context, models.EquipmentFilter) ([]models.EquipmentRequest, error)
	EquipmentTypes(context.Context) ([]models.EquipmentType, error)
	StorageGroups(context.Context) ([]models.StorageGroup, error)
	UserName(context.Context, int64) (string, error)
}

const (
	// historyDays are kept at hand: the days of the journal to choose and the log of a unit.
	historyDays = 14
	maxEmployee = 200
	maxReadings = 500
	maxComment  = 500
)

type Service struct {
	storage  Storage
	timezone string
	clock    func() time.Time
}

func New(s Storage, timezone string) *Service {
	return &Service{storage: s, timezone: timezone, clock: time.Now}
}

// WithClock replaces the clock (the tests run a day of a store).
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

// times is the moment of an answer for the day ("" — today) and whether it is today; a day out of the history is invalid.
func (s *Service) times(day string) (models.TemperatureTime, moment, error) {
	now := s.now()
	t := models.TemperatureTime{Now: now.Format("2006-01-02T15:04"), Today: now.Format(time.DateOnly), Day: day, First: now.AddDate(0, 0, 1-historyDays).Format(time.DateOnly)}
	if day == "" {
		t.Day = t.Today
	}
	if _, err := time.Parse(time.DateOnly, t.Day); err != nil || t.Day < t.First || t.Day > t.Today {
		return t, moment{}, services.ErrInvalid
	}
	m := moment{t.Day, now.Hour()*60 + now.Minute()}
	if t.Day < t.Today {
		m.now = 24 * 60
	}
	return t, m, nil
}

func validStore(v *string) bool {
	id, err := uuid.Parse(*v)
	*v = id.String()
	return err == nil && id != uuid.Nil
}

func byUnit(list []models.TemperatureReading) map[int64][]models.TemperatureReading {
	out := map[int64][]models.TemperatureReading{}
	for _, r := range list {
		out[r.UnitID] = append(out[r.UnitID], r)
	}
	return out
}

// journal is the stores of the day (store "" — all) with their units; the units keep the readings of the day only for one store.
func (s *Service) journal(ctx context.Context, t models.TemperatureTime, m moment, store string) (stores []models.TemperatureStore, units []models.TemperatureUnit, started string, err error) {
	if stores, err = s.storage.TemperatureStores(ctx, t.Day, store); err != nil {
		return
	}
	if units, err = s.storage.TemperatureUnits(ctx, store, 0); err != nil {
		return
	}
	checks, err := s.storage.TemperatureChecks(ctx, t.Day, store)
	if err != nil {
		return
	}
	if started, err = s.storage.TemperatureStarted(ctx); err != nil {
		return
	}
	today := t.Day == t.Today
	var ofDay, ofUnit map[int64][]models.TemperatureReading
	if !today || store != "" {
		list, e := s.storage.TemperatureReadings(ctx, t.Day, t.Day, store, 0)
		if e != nil {
			return nil, nil, "", e
		}
		ofDay = byUnit(list)
		ofUnit = ofDay
	}
	// Today a unit is out of order since its last norm, whenever it was; a past day is told by its own readings.
	requests := map[int64]*models.EquipmentRequest{}
	if today {
		open, e := s.storage.EquipmentRequests(ctx, models.EquipmentFilter{StoreID: store})
		if e != nil {
			return nil, nil, "", e
		}
		for i := range open {
			open[i].Late = equipmentrequest.Late(open[i], t.Now)
			requests[open[i].Unit.ID] = &open[i]
		}
		list, e := s.storage.TemperatureProblems(ctx, store)
		if e != nil {
			return nil, nil, "", e
		}
		ofUnit = byUnit(list)
	}
	slots := map[string]*models.TemperatureCheck{}
	for i := range checks {
		slots[checks[i].StoreID+checks[i].Slot] = &checks[i]
	}
	index := map[string]*models.TemperatureStore{}
	for i := range stores {
		v := &stores[i]
		index[v.ID] = v
		if v.NA = notMeasured(*v, t.Day); v.NA == "" {
			// The day a store gets its equipment entered is not held against it.
			begun := (v.Testing || started != "" && t.Day >= started) && t.Day > v.ColdDay
			v.Morning = slot(models.TemperatureMorning, *v, slots[v.ID+models.TemperatureMorning], m, today, begun)
			v.Evening = slot(models.TemperatureEvening, *v, slots[v.ID+models.TemperatureEvening], m, today, begun)
		}
	}
	for i := range units {
		u := &units[i]
		u.Readings = ofDay[u.ID]
		if u.Readings == nil {
			u.Readings = []models.TemperatureReading{}
		}
		u.Request = requests[u.ID]
		v := index[u.StoreID]
		if v == nil {
			continue
		}
		if u.Problem = Problem(ofUnit[u.ID], m, v.Closes); u.Problem == nil {
			continue
		}
		equipmentrequest.Repaired(u.Problem, u.Request, m.day, m.now, v.Closes)
		if u.Problem.Off {
			v.Off++
		} else {
			v.Alarm++
		}
	}
	return
}

// Day is the journals of the stores on the day ("" — today) for the office.
func (s *Service) Day(ctx context.Context, day string) (models.TemperatureDay, error) {
	t, m, err := s.times(day)
	if err != nil {
		return models.TemperatureDay{}, err
	}
	stores, units, started, err := s.journal(ctx, t, m, "")
	if err != nil {
		return models.TemperatureDay{}, services.PersonnelError(err)
	}
	out := models.TemperatureDay{TemperatureTime: t, Started: started, Stores: []models.TemperatureStore{}, Problems: []models.TemperatureUnit{}}
	open := map[string]bool{}
	for _, v := range stores {
		if v.Status == "on" || v.Testing {
			open[v.ID] = true
			out.Stores = append(out.Stores, v)
		}
	}
	for _, u := range units {
		if u.Problem != nil && open[u.StoreID] && t.Day == t.Today {
			out.Problems = append(out.Problems, u)
		}
	}
	return out, nil
}

func (s *Service) sheet(ctx context.Context, store string, t models.TemperatureTime, m moment) (models.TemperatureSheet, error) {
	stores, units, _, err := s.journal(ctx, t, m, store)
	if err != nil {
		return models.TemperatureSheet{}, services.PersonnelError(err)
	}
	if len(stores) == 0 {
		return models.TemperatureSheet{}, services.ErrNotFound
	}
	return models.TemperatureSheet{TemperatureTime: t, Store: stores[0], Units: units}, nil
}

// Sheet is the journal of a store on the day.
func (s *Service) Sheet(ctx context.Context, store, day string) (models.TemperatureSheet, error) {
	t, m, err := s.times(day)
	if err != nil || !validStore(&store) {
		return models.TemperatureSheet{}, services.ErrInvalid
	}
	return s.sheet(ctx, store, t, m)
}

// Log is the readings of a unit for the last days.
func (s *Service) Log(ctx context.Context, unit int64) (models.TemperatureLog, error) {
	if unit <= 0 {
		return models.TemperatureLog{}, services.ErrInvalid
	}
	t, _, _ := s.times("")
	units, err := s.storage.TemperatureUnits(ctx, "", unit)
	if err != nil {
		return models.TemperatureLog{}, services.PersonnelError(err)
	}
	if len(units) == 0 {
		return models.TemperatureLog{}, services.ErrNotFound
	}
	list, err := s.storage.TemperatureReadings(ctx, t.First, t.Today, "", unit)
	if err != nil {
		return models.TemperatureLog{}, services.PersonnelError(err)
	}
	units[0].Readings = []models.TemperatureReading{}
	return models.TemperatureLog{Today: t.Today, From: t.First, Unit: units[0], Readings: list}, nil
}

// Store is the journal of today for the store itself.
func (s *Service) Store(ctx context.Context, store string) (models.TemperatureStoreView, error) {
	sheet, err := s.Sheet(ctx, store, "")
	if err != nil {
		return models.TemperatureStoreView{}, err
	}
	out := models.TemperatureStoreView{TemperatureSheet: sheet}
	if out.Types, err = s.storage.EquipmentTypes(ctx); err == nil {
		out.Groups, err = s.storage.StorageGroups(ctx)
	}
	return out, services.PersonnelError(err)
}

// Save takes a check of a store and answers with its journal. A slot takes all the cooled units and the room; it is handed in
// once, a correction (Fix) — till the deadline. A control takes the units measured. The readings open and close the requests
// of the equipment.
func (s *Service) Save(ctx context.Context, in models.TemperatureInput, user int64) (models.TemperatureStoreView, error) {
	none := models.TemperatureStoreView{}
	in.Employee = strings.TrimSpace(in.Employee)
	control := in.Slot == models.TemperatureControl
	if !validStore(&in.StoreID) || !control && in.Slot != models.TemperatureMorning && in.Slot != models.TemperatureEvening ||
		control && (in.Fix || in.Room != nil) || !control && !validValue(in.Room) ||
		utf8.RuneCountInString(in.Employee) > maxEmployee || len(in.Readings) == 0 || len(in.Readings) > maxReadings {
		return none, services.ErrInvalid
	}
	now := s.now()
	t, m, _ := s.times("")
	sheet, err := s.sheet(ctx, in.StoreID, t, m)
	if err != nil {
		return none, err
	}
	if sheet.Store.NA != "" {
		return none, services.ErrConflict
	}
	if in.Employee == "" {
		if in.Employee, err = s.storage.UserName(ctx, user); err != nil {
			return none, services.PersonnelError(err)
		}
	}
	c := models.TemperatureCheck{StoreID: in.StoreID, Day: t.Day, Slot: in.Slot, At: now.Format("2006-01-02T15:04:05"), Room: in.Room, Employee: in.Employee, UserID: user}
	if !control {
		v := sheet.Store.Morning
		if in.Slot == models.TemperatureEvening {
			v = sheet.Store.Evening
		}
		if in.Fix && !v.Fix || !in.Fix && !v.Fill {
			return none, services.ErrConflict
		}
		c.Due = t.Day + "T" + v.Due + ":00"
		if in.Fix {
			c.At, c.FixedAt = v.At, c.At
		}
	}
	units := map[int64]models.TemperatureUnit{}
	for _, u := range sheet.Units {
		units[u.ID] = u
	}
	for _, r := range in.Readings {
		u, ok := units[r.UnitID]
		r.Comment = strings.TrimSpace(r.Comment)
		if !ok || r.Off != (r.Value == nil) || !r.Off && !validValue(r.Value) || utf8.RuneCountInString(r.Comment) > maxComment {
			return none, services.ErrInvalid
		}
		delete(units, r.UnitID)
		state := models.TemperatureOff
		if !r.Off {
			state = State(u.Mode, *r.Value)
		}
		was := u.Problem
		if in.Fix {
			was = before(u, in.Slot, m, sheet.Store.Closes)
		}
		if u.Request == nil && !r.Request && needsReport(was, state) && !r.Reported {
			return none, services.ErrInvalid
		}
		if !in.Fix || corrects(u, in.Slot, r.Value, state) {
			reading := equipmentrequest.Reading{StoreID: in.StoreID, UnitID: u.ID, Value: r.Value, State: state, Was: was, Ask: r.Request, Comment: r.Comment,
				Fix: in.Fix, At: now.Format("2006-01-02T15:04:05"), Author: in.Employee, UserID: user}
			if due := m.now + controlEvery; state != models.TemperatureOff && due <= minutes(sheet.Store.Closes) {
				reading.Control = clock(due)
			}
			if q, changed := equipmentrequest.Measure(u.Request, reading); changed {
				c.Requests = append(c.Requests, q)
			}
		}
		c.Readings = append(c.Readings, models.TemperatureReading{UnitID: u.ID, Value: r.Value, State: state, Reported: r.Reported && state != models.TemperatureOK})
	}
	if !control && len(units) > 0 {
		return none, services.ErrInvalid
	}
	if err = s.storage.SaveTemperatureCheck(ctx, c, in.Fix); err != nil {
		return none, services.PersonnelError(err)
	}
	return s.Store(ctx, in.StoreID)
}

// corrects tells whether the correction of the slot changes the last reading of the unit.
func corrects(u models.TemperatureUnit, slot string, value *float64, state string) bool {
	if len(u.Readings) == 0 {
		return true
	}
	last := u.Readings[len(u.Readings)-1]
	same := last.State == state && (last.Value == nil) == (value == nil) && (value == nil || *last.Value == *value)
	return last.Slot == slot && !same
}

// before is what was wrong with the unit without the slot being corrected: a correction is not a second measurement.
func before(u models.TemperatureUnit, slot string, m moment, closes string) *models.TemperatureProblem {
	list := []models.TemperatureReading{}
	for _, r := range u.Readings {
		if r.Slot == slot {
			break
		}
		list = append(list, r)
	}
	p := Problem(list, m, closes)
	if u.Problem != nil && u.Problem.Since[:10] < m.day {
		// It was out of order before today: what the store told then still counts.
		if p == nil {
			p = &models.TemperatureProblem{}
		}
		p.Reported = u.Problem.Reported
	}
	return p
}
