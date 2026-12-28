// Package equipmentrequest is «Заявки» of the equipment: the store opens a request with a reading of the temperature and
// closes it with the norm (rules.go, called by the package temperature), the office gives it to a technician or to a
// contractor, the technician works on it from his phone.
package equipmentrequest

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type Storage interface {
	EquipmentRequests(context.Context, models.EquipmentFilter) ([]models.EquipmentRequest, error)
	EquipmentEvents(ctx context.Context, ids []int64) (map[int64][]models.EquipmentEvent, error)
	SaveEquipmentRequest(context.Context, models.EquipmentRequest) error
	EquipmentUnit(ctx context.Context, id int64) (models.ServiceStore, models.EquipmentUnit, error)
	EquipmentRequestStores(context.Context) ([]models.ServiceStore, error)
	EquipmentContractors(context.Context) ([]models.EquipmentContractor, error)
	SaveEquipmentContractor(context.Context, int64, models.EquipmentContractorInput) (int64, error)
	Technicians(ctx context.Context, user int64) ([]models.Technician, error)
	TemperatureStores(ctx context.Context, day, store string) ([]models.TemperatureStore, error)
	TemperatureReadings(ctx context.Context, from, to, store string, unit int64) ([]models.TemperatureReading, error)
	EquipmentTypes(context.Context) ([]models.EquipmentType, error)
	StorageGroups(context.Context) ([]models.StorageGroup, error)
	UserName(context.Context, int64) (string, error)
}

const (
	// The closed requests kept at hand: of the office and of a technician; the readings of a unit on its card.
	officeDays  = 90
	serviceDays = 30
	logDays     = 14
	maxComment  = 500
	maxPart     = 200
	maxAhead    = 366 // days to a term
	maxWorks    = 10
)

type Service struct {
	storage  Storage
	timezone string
	clock    func() time.Time
}

func New(s Storage, timezone string) *Service {
	return &Service{storage: s, timezone: timezone, clock: time.Now}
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

func text(v *string, limit int) bool {
	*v = strings.TrimSpace(*v)
	return utf8.RuneCountInString(*v) <= limit
}

func (s *Service) list(ctx context.Context, f models.EquipmentFilter, now string) ([]models.EquipmentRequest, error) {
	list, err := s.storage.EquipmentRequests(ctx, f)
	for i := range list {
		list[i].Late = Late(list[i], now)
	}
	return list, services.PersonnelError(err)
}

// one finds a request with its history.
func (s *Service) one(ctx context.Context, id int64) (models.EquipmentRequest, error) {
	if id <= 0 {
		return models.EquipmentRequest{}, services.ErrInvalid
	}
	list, err := s.list(ctx, models.EquipmentFilter{ID: id}, s.now().Format(stamp))
	if err != nil {
		return models.EquipmentRequest{}, err
	}
	if len(list) == 0 {
		return models.EquipmentRequest{}, services.ErrNotFound
	}
	return list[0], s.events(ctx, list)
}
func (s *Service) events(ctx context.Context, list []models.EquipmentRequest) error {
	ids := []int64{}
	for _, q := range list {
		ids = append(ids, q.ID)
	}
	events, err := s.storage.EquipmentEvents(ctx, ids)
	for i := range list {
		if e := events[list[i].ID]; e != nil {
			list[i].Events = e
		}
	}
	return services.PersonnelError(err)
}

// Office is «Заявки»: the open requests, the ones closed for the last days, who may do them, the stores of the contractors.
func (s *Service) Office(ctx context.Context) (models.EquipmentOffice, error) {
	now := s.now()
	out := models.EquipmentOffice{Now: now.Format(minute), From: now.AddDate(0, 0, 1-officeDays).Format(time.DateOnly)}
	var err error
	if out.Requests, err = s.list(ctx, models.EquipmentFilter{ClosedFrom: out.From}, now.Format(stamp)); err != nil {
		return out, err
	}
	if out.Technicians, err = s.storage.Technicians(ctx, 0); err == nil {
		if out.Contractors, err = s.storage.EquipmentContractors(ctx); err == nil {
			out.Stores, err = s.storage.EquipmentRequestStores(ctx)
		}
	}
	return out, services.PersonnelError(err)
}

// Request is a request with its history.
func (s *Service) Request(ctx context.Context, id int64) (models.EquipmentRequest, error) {
	return s.one(ctx, id)
}

// change stores a request with a new event and answers with it.
func (s *Service) change(ctx context.Context, q models.EquipmentRequest, text, comment, author string, user int64) (models.EquipmentRequest, error) {
	if comment != "" {
		text += ". " + comment
	}
	note(&q, s.now().Format(stamp), text, author, user)
	if err := s.storage.SaveEquipmentRequest(ctx, q); err != nil {
		return models.EquipmentRequest{}, services.PersonnelError(err)
	}
	return s.one(ctx, q.ID)
}

// visit checks the time of a visit YYYY-MM-DDTHH:MM: not in the past.
func (s *Service) visit(v string) bool {
	t, err := time.Parse(minute, v)
	now := s.now()
	return err == nil && v >= now.Format(minute) && t.Format(time.DateOnly) <= now.AddDate(0, 0, maxAhead).Format(time.DateOnly)
}
func (s *Service) due(v string) bool {
	now := s.now()
	_, err := time.Parse(time.DateOnly, v)
	return err == nil && v >= now.Format(time.DateOnly) && v <= now.AddDate(0, 0, maxAhead).Format(time.DateOnly)
}

// contractor finds a contractor a request may be given to: one the company works with, or the one that has it already.
func (s *Service) contractor(ctx context.Context, id int64, q models.EquipmentRequest) (models.EquipmentContractor, error) {
	list, err := s.storage.EquipmentContractors(ctx)
	if err != nil {
		return models.EquipmentContractor{}, services.PersonnelError(err)
	}
	for _, c := range list {
		if c.ID == id && (c.Active || q.ContractorID != nil && *q.ContractorID == id) {
			return c, nil
		}
	}
	return models.EquipmentContractor{}, services.ErrInvalid
}

// Assign gives an open request to a technician or to a contractor.
func (s *Service) Assign(ctx context.Context, id int64, in models.EquipmentAssign, user int64) (models.EquipmentRequest, error) {
	none := models.EquipmentRequest{}
	if !text(&in.Comment, maxComment) || (in.TechnicianID > 0) == (in.ContractorID > 0) ||
		in.TechnicianID > 0 && (in.Due != "" || in.Visit != "" && !s.visit(in.Visit)) || in.ContractorID > 0 && (in.Visit != "" || !s.due(in.Due)) {
		return none, services.ErrInvalid
	}
	q, err := s.one(ctx, id)
	if err != nil {
		return none, err
	}
	if q.Status == models.EquipmentDone {
		return none, services.ErrConflict
	}
	author, err := s.storage.UserName(ctx, user)
	if err != nil {
		return none, services.PersonnelError(err)
	}
	q.RepairedAt, q.Part = "", ""
	if in.ContractorID > 0 {
		c, e := s.contractor(ctx, in.ContractorID, q)
		if e != nil {
			return none, e
		}
		q.Status, q.ContractorID, q.TechnicianID, q.Visit, q.Due = models.EquipmentExt, &in.ContractorID, nil, "", in.Due
		return s.change(ctx, q, "Центральный офис передал подрядчику: "+c.Name+", срок до "+short(in.Due), in.Comment, author, user)
	}
	list, err := s.storage.Technicians(ctx, in.TechnicianID)
	if err != nil {
		return none, services.PersonnelError(err)
	}
	if len(list) == 0 {
		return none, services.ErrInvalid
	}
	q.Status, q.TechnicianID, q.ContractorID, q.Visit, q.Due = models.EquipmentWork, &in.TechnicianID, nil, in.Visit, ""
	line := "Центральный офис назначил мастера: " + list[0].Name
	if in.Visit != "" {
		line += ", " + visitText(in.Visit, s.now().Format(time.DateOnly))
	}
	return s.change(ctx, q, line, in.Comment, author, user)
}

// SaveContractor adds (id 0) or changes a contractor with its stores: a store given to it leaves the other one.
func (s *Service) SaveContractor(ctx context.Context, id int64, in models.EquipmentContractorInput) (int64, error) {
	if id < 0 || !text(&in.Name, 100) || in.Name == "" || !text(&in.Contact, 100) || !text(&in.Phone, 40) || !text(&in.Email, 100) || !text(&in.Note, maxComment) || in.Days < 1 || in.Days > 60 {
		return 0, services.ErrInvalid
	}
	for i, v := range in.StoreIDs {
		u, err := uuid.Parse(v)
		if err != nil {
			return 0, services.ErrInvalid
		}
		in.StoreIDs[i] = u.String()
	}
	slices.Sort(in.StoreIDs)
	in.StoreIDs = slices.Compact(in.StoreIDs)
	id, err := s.storage.SaveEquipmentContractor(ctx, id, in)
	return id, services.PersonnelError(err)
}

// marks is what the units are marked by.
func (s *Service) marks(ctx context.Context) (out models.EquipmentMarks, err error) {
	if out.Types, err = s.storage.EquipmentTypes(ctx); err == nil {
		out.Groups, err = s.storage.StorageGroups(ctx)
	}
	return out, services.PersonnelError(err)
}

// Store is the requests of a store for itself: the open ones and the ones closed today, with their history.
func (s *Service) Store(ctx context.Context, store string) (models.EquipmentStoreRequests, error) {
	now := s.now()
	out := models.EquipmentStoreRequests{Now: now.Format(minute)}
	id, err := uuid.Parse(store)
	if err != nil {
		return out, services.ErrInvalid
	}
	if out.Requests, err = s.list(ctx, models.EquipmentFilter{StoreID: id.String(), ClosedFrom: now.Format(time.DateOnly)}, now.Format(stamp)); err != nil {
		return out, err
	}
	if err = s.events(ctx, out.Requests); err != nil {
		return out, err
	}
	out.EquipmentMarks, err = s.marks(ctx)
	return out, err
}

/* ---------- the technician ---------- */

// me is the user as a technician; an administrator who is not one sees all the regions.
func (s *Service) me(ctx context.Context, user int64) (models.Technician, error) {
	list, err := s.storage.Technicians(ctx, user)
	if err != nil {
		return models.Technician{}, services.PersonnelError(err)
	}
	if len(list) > 0 {
		return list[0], nil
	}
	name, err := s.storage.UserName(ctx, user)
	return models.Technician{ID: user, Name: name, RegionIDs: []int64{}, Regions: []string{}}, services.PersonnelError(err)
}

// hours adds the hours of today to the stores of the requests.
func (s *Service) hours(ctx context.Context, day, store string) (map[string]models.TemperatureStore, error) {
	list, err := s.storage.TemperatureStores(ctx, day, store)
	out := map[string]models.TemperatureStore{}
	for _, v := range list {
		out[v.ID] = v
	}
	return out, services.PersonnelError(err)
}

func own(q models.EquipmentRequest, user int64) bool {
	return q.TechnicianID != nil && *q.TechnicianID == user
}

// Mine is the page of a technician.
func (s *Service) Mine(ctx context.Context, user int64) (models.EquipmentService, error) {
	now := s.now()
	out := models.EquipmentService{Now: now.Format(minute), From: now.AddDate(0, 0, 1-serviceDays).Format(time.DateOnly), Requests: []models.EquipmentRequest{}}
	var err error
	if out.Me, err = s.me(ctx, user); err != nil {
		return out, err
	}
	list, err := s.list(ctx, models.EquipmentFilter{ClosedFrom: out.From}, now.Format(stamp))
	if err != nil {
		return out, err
	}
	hours, err := s.hours(ctx, now.Format(time.DateOnly), "")
	if err != nil {
		return out, err
	}
	for _, q := range list {
		near := len(out.Me.RegionIDs) == 0 || q.Store.RegionID != nil && slices.Contains(out.Me.RegionIDs, *q.Store.RegionID)
		if own(q, user) || near && (q.Status == models.EquipmentNew || q.Status == models.EquipmentExt) {
			h := hours[q.Store.ID]
			q.Store.Opens, q.Store.Closes = h.Opens, h.Closes
			out.Requests = append(out.Requests, q)
		}
	}
	if out.Contractors, err = s.storage.EquipmentContractors(ctx); err != nil {
		return out, services.PersonnelError(err)
	}
	out.EquipmentMarks, err = s.marks(ctx)
	return out, err
}

func (s *Service) card(ctx context.Context, store models.ServiceStore, unit models.EquipmentUnit, q *models.EquipmentRequest) (models.EquipmentCard, error) {
	now := s.now()
	out := models.EquipmentCard{Now: now.Format(minute), From: now.AddDate(0, 0, 1-logDays).Format(time.DateOnly), Store: store, Unit: unit, Request: q}
	hours, err := s.hours(ctx, now.Format(time.DateOnly), store.ID)
	if err != nil {
		return out, err
	}
	out.Store.Opens, out.Store.Closes = hours[store.ID].Opens, hours[store.ID].Closes
	out.Readings, err = s.storage.TemperatureReadings(ctx, out.From, now.Format(time.DateOnly), "", unit.ID)
	return out, services.PersonnelError(err)
}

// Card is a request for a technician.
func (s *Service) Card(ctx context.Context, id int64) (models.EquipmentCard, error) {
	q, err := s.one(ctx, id)
	if err != nil {
		return models.EquipmentCard{}, err
	}
	return s.card(ctx, q.Store, q.Unit, &q)
}

// Scan is the unit by the code of its label with its open request.
func (s *Service) Scan(ctx context.Context, unit int64) (models.EquipmentCard, error) {
	none := models.EquipmentCard{}
	if unit <= 0 {
		return none, services.ErrInvalid
	}
	store, u, err := s.storage.EquipmentUnit(ctx, unit)
	if err != nil {
		return none, services.PersonnelError(err)
	}
	list, err := s.list(ctx, models.EquipmentFilter{UnitID: unit}, s.now().Format(stamp))
	if err != nil {
		return none, err
	}
	if len(list) == 0 {
		return s.card(ctx, store, u, nil)
	}
	if err = s.events(ctx, list); err != nil {
		return none, err
	}
	return s.card(ctx, store, u, &list[0])
}

// Act is a step of a technician. He takes the free requests and the ones of the contractors; the rest is for his own.
func (s *Service) Act(ctx context.Context, id int64, in models.EquipmentAction, user int64) (models.EquipmentCard, error) {
	none := models.EquipmentCard{}
	if !text(&in.Comment, maxComment) || !text(&in.Part, maxPart) || len(in.Works) > maxWorks || in.Visit != "" && !s.visit(in.Visit) || in.Due != "" && !s.due(in.Due) {
		return none, services.ErrInvalid
	}
	q, err := s.one(ctx, id)
	if err != nil {
		return none, err
	}
	who, err := s.me(ctx, user)
	if err != nil {
		return none, err
	}
	var line string
	mine, ext := own(q, user), q.Status == models.EquipmentExt
	working := mine && (q.Status == models.EquipmentWork || q.Status == models.EquipmentBack)
	allowed := func(ok bool) error {
		if !ok {
			return services.ErrConflict
		}
		return nil
	}
	today := s.now().Format(time.DateOnly)
	// A contractor's work is finished by the technician who has seen it.
	prefix := ""
	if ext {
		prefix = "Ответ подрядчика " + q.Contractor + ": "
	}
	switch in.Action {
	case models.EquipmentActTake:
		err = allowed(q.Status == models.EquipmentNew || ext)
		q.Status, q.TechnicianID, q.ContractorID, q.Visit, q.Due = models.EquipmentWork, &user, nil, in.Visit, ""
		line = "Взято в работу: " + who.Name
		if in.Visit != "" {
			line += ", " + visitText(in.Visit, today)
		}
	case models.EquipmentActVisit:
		if in.Visit == "" {
			return none, services.ErrInvalid
		}
		err = allowed(working || mine && (q.Status == models.EquipmentPart || q.Status == models.EquipmentReplace))
		line = "Время выезда: "
		if q.Visit != "" {
			line = "Выезд перенесён: "
		} else if q.Status == models.EquipmentPart {
			line = "Запчасть есть, время выезда: "
		}
		q.Status, q.Visit, q.ContractorID, q.Due, q.Part = models.EquipmentWork, in.Visit, nil, "", ""
		line += visitText(in.Visit, today)
	case models.EquipmentActExt:
		if in.Due == "" {
			return none, services.ErrInvalid
		}
		if err = allowed(working || ext || q.Status == models.EquipmentNew || mine && (q.Status == models.EquipmentPart || q.Status == models.EquipmentReplace)); err != nil {
			break
		}
		c, e := s.contractor(ctx, in.ContractorID, q)
		if e != nil {
			return none, e
		}
		line = "Передано подрядчику: " + c.Name + ", срок до " + short(in.Due)
		if ext && *q.ContractorID == c.ID {
			line = "Новый срок у подрядчика до " + short(in.Due)
		}
		q.Status, q.ContractorID, q.TechnicianID, q.Visit, q.Due, q.Part = models.EquipmentExt, &c.ID, &user, "", in.Due, ""
	case models.EquipmentActRepair:
		other := false
		for i := range in.Works {
			if !text(&in.Works[i], 60) || in.Works[i] == "" {
				return none, services.ErrInvalid
			}
			other = other || in.Works[i] == otherWork
		}
		if len(in.Works) == 0 || other && in.Comment == "" || in.Value == nil || *in.Value < -60 || *in.Value > 45 || math.Abs(*in.Value*10-math.Round(*in.Value*10)) > 1e-6 {
			return none, services.ErrInvalid
		}
		err = allowed(working || ext)
		works := slices.DeleteFunc(slices.Clone(in.Works), func(v string) bool { return v == otherWork })
		if in.Comment != "" {
			works = append(works, in.Comment)
		}
		if ext {
			prefix = "Подрядчик " + q.Contractor + " закончил работу: "
		}
		line = prefix + strings.Join(works, ", ") + ". После ремонта " + Temp(*in.Value) + " °C"
		in.Comment = ""
		q.Status, q.TechnicianID, q.Visit, q.Due, q.RepairedAt = models.EquipmentCheck, &user, "", "", s.now().Format(stamp)
	case models.EquipmentActPart:
		if in.Part == "" || in.Due == "" {
			return none, services.ErrInvalid
		}
		err = allowed(working || ext)
		line = prefix + "Нужна запчасть: " + in.Part + ", до " + short(in.Due)
		q.Status, q.TechnicianID, q.ContractorID, q.Visit, q.Due, q.Part = models.EquipmentPart, &user, nil, "", in.Due, in.Part
	case models.EquipmentActReplace:
		if in.Comment == "" {
			return none, services.ErrInvalid
		}
		err = allowed(working || ext)
		line = prefix + "Нужна замена: " + in.Comment
		in.Comment = ""
		q.Status, q.TechnicianID, q.ContractorID, q.Visit, q.Due = models.EquipmentReplace, &user, nil, "", ""
	case models.EquipmentActReopen:
		err = allowed(mine && q.Status == models.EquipmentCheck)
		line = "Заявка возвращена в работу"
		q.Status, q.ContractorID, q.RepairedAt = models.EquipmentWork, nil, ""
	default:
		return none, services.ErrInvalid
	}
	if err != nil {
		return none, err
	}
	if q, err = s.change(ctx, q, line, in.Comment, who.Name, user); err != nil {
		return none, err
	}
	return s.card(ctx, q.Store, q.Unit, &q)
}

// otherWork is the work told by the comment.
const otherWork = "Другое"
