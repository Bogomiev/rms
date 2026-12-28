package supply

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/services"
)

// Quantity is a quantity of a store: a multiple of the pack (rounded up), not above the limit unless free (the first
// request of a new store, the typical set).
func Quantity(i models.SupplyItem, v int, free bool) int {
	v = max(0, min(v, maxQuantity))
	v = (v + i.Pack - 1) / i.Pack * i.Pack
	top := maxQuantity / i.Pack * i.Pack
	if i.Max > 0 && !free {
		top = i.Max / i.Pack * i.Pack
	}
	return min(v, top)
}

var kindNames = map[string]string{models.SupplyExtra: "дозаявка", models.SupplyNewStore: "новый магазин"}

func positions(n int) string {
	word := "позиций"
	if k := n % 10; n%100 < 11 || n%100 > 14 {
		if k == 1 {
			word = "позиция"
		} else if k > 1 && k < 5 {
			word = "позиции"
		}
	}
	return fmt.Sprintf("%d %s", n, word)
}
func short(day string) string { return day[8:10] + "." + day[5:7] }

// who makes a change: the name in the history and the user signed in.
type who struct {
	name string
	user int64
}

func note(r *models.SupplyRequest, m moment, w who, text string) {
	r.History = append(r.History, models.SupplyHistory{At: m.stamp, Text: text, Author: w.name, UserID: w.user})
}

// move sets the status of a request: the picking starts with all to ship, a return before it forgets what was gathered,
// the days of the later statuses are forgotten.
func move(r *models.SupplyRequest, to int, m moment, w who, text string) {
	if to > models.SupplyNew {
		r.Reason = ""
	}
	for i := range r.Lines {
		l := &r.Lines[i]
		if to == models.SupplyPicking && r.Status == models.SupplySubmitted {
			v := l.ToShip
			l.Shipped = &v
		}
		if to < models.SupplyPicking {
			l.Shipped, l.Needed, l.Picked = nil, nil, false
		}
		if to < models.SupplyReceived {
			l.Received = nil
		}
	}
	if to < models.SupplyShipped {
		r.PickedBy, r.PickedAt = "", ""
	}
	r.Status = to
	for i := to; i < len(r.Dates); i++ {
		r.Dates[i] = ""
	}
	r.Dates[to] = m.today
	note(r, m, w, text)
}

func canFill(r models.SupplyRequest, today string) bool {
	return r.Status == models.SupplyNew && today <= r.Deadline()
}

// fill puts the form of the store into the request: the ordered quantities and the rests. A position out of the form is
// left out unless the request has it already.
func fill(r *models.SupplyRequest, c models.SupplyCatalog, lines []models.SupplyDraftLine) error {
	free := r.Kind == models.SupplyNewStore
	out := []models.SupplyLine{}
	seen := map[int64]bool{}
	for _, v := range lines {
		if seen[v.ItemID] || v.Ordered < 0 || v.Rest != nil && (*v.Rest < 0 || *v.Rest > maxQuantity) {
			return services.ErrInvalid
		}
		seen[v.ItemID] = true
		item, ok := c.Item(v.ItemID)
		if !ok || !item.Active && r.Line(v.ItemID) == nil {
			continue
		}
		l := models.SupplyLine{ItemID: v.ItemID, Ordered: Quantity(item, v.Ordered, free), Rest: v.Rest}
		if l.Ordered > 0 || l.Rest != nil {
			out = append(out, l)
		}
	}
	r.Lines = out
	return nil
}

// submit takes the filled request: something is ordered, the rests that must be told are told (a new store has none).
func submit(r *models.SupplyRequest, c models.SupplyCatalog, rests bool, m moment, w who, text string) error {
	ordered := 0
	for i := range r.Lines {
		l := &r.Lines[i]
		if l.Ordered > 0 {
			ordered++
			if item, ok := c.Item(l.ItemID); ok && rests && item.RestRequired && l.Rest == nil && r.Kind != models.SupplyNewStore {
				return services.ErrInvalid
			}
		}
		l.ToShip = l.Ordered
	}
	if ordered == 0 {
		return services.ErrInvalid
	}
	move(r, models.SupplySubmitted, m, w, text)
	return nil
}

// change runs a rule on a request in one transaction and returns the request after it.
func (s *Service) change(ctx context.Context, id int64, m moment, f func(*models.SupplyRequest, models.SupplyCatalog) error) (models.SupplyRequest, error) {
	if id <= 0 {
		return models.SupplyRequest{}, services.ErrInvalid
	}
	if err := s.storage.UpdateSupplyRequests(ctx, []int64{id}, m.today, f); err != nil {
		return models.SupplyRequest{}, services.PersonnelError(err)
	}
	return s.one(ctx, id, m.today)
}
func (s *Service) one(ctx context.Context, id int64, today string) (models.SupplyRequest, error) {
	list, err := s.storage.SupplyRequests(ctx, models.SupplyFilter{IDs: []int64{id}, Lines: true, History: true}, today)
	if err != nil {
		return models.SupplyRequest{}, services.PersonnelError(err)
	}
	if len(list) == 0 {
		return models.SupplyRequest{}, services.ErrNotFound
	}
	return list[0], nil
}
func (s *Service) office(ctx context.Context, user int64) (who, error) {
	name, err := s.storage.UserName(ctx, user)
	return who{name, user}, services.PersonnelError(err)
}

/* ---------- the central office ---------- */

// Requests is the list of the office for a month (YYYY-MM or all).
func (s *Service) Requests(ctx context.Context, month string) (models.SupplyRequests, error) {
	if _, ok := day(month + "-01"); month != "all" && !ok {
		return models.SupplyRequests{}, services.ErrInvalid
	}
	today := s.moment().today
	first, err := s.storage.SupplyFirstDay(ctx)
	if err != nil {
		return models.SupplyRequests{}, services.PersonnelError(err)
	}
	if first == "" || first > today {
		first = today
	}
	list, err := s.storage.SupplyRequests(ctx, models.SupplyFilter{Month: month}, today)
	return models.SupplyRequests{Today: today, First: first[:7], Requests: list}, services.PersonnelError(err)
}

// Request is the card of a request.
func (s *Service) Request(ctx context.Context, id int64) (models.SupplyRequest, error) {
	return s.one(ctx, id, s.moment().today)
}

// Print is the requests with their lines for the invoices and the markers.
func (s *Service) Print(ctx context.Context, ids []int64) ([]models.SupplyRequest, error) {
	if len(ids) == 0 || len(ids) > maxIDs {
		return nil, services.ErrInvalid
	}
	v, err := s.storage.SupplyRequests(ctx, models.SupplyFilter{IDs: ids, Lines: true}, s.moment().today)
	return v, services.PersonnelError(err)
}

// Create makes a request out of the schedule: an extra one of a working store or the first one of a new store with the
// typical set.
func (s *Service) Create(ctx context.Context, in models.SupplyRequestInput, user int64) (models.SupplyRequest, error) {
	m := s.moment()
	store, err := uuid.Parse(in.StoreID)
	_, okTo := day(in.To)
	_, okDeliver := day(in.Deliver)
	if err != nil || kindNames[in.Kind] == "" || !okTo || in.To < m.today || in.Deliver != "" && (!okDeliver || in.Deliver < in.To) {
		return models.SupplyRequest{}, services.ErrInvalid
	}
	w, err := s.office(ctx, user)
	if err != nil {
		return models.SupplyRequest{}, err
	}
	_, stores, err := s.storage.SupplyGroups(ctx)
	if err != nil {
		return models.SupplyRequest{}, services.PersonnelError(err)
	}
	i := slices.IndexFunc(stores, func(v models.SupplyStore) bool { return v.ID == store.String() })
	if i < 0 {
		return models.SupplyRequest{}, services.ErrNotFound
	}
	// A new store has had no requests; an extra one is for a store already working with them.
	if fresh := !stores[i].Requests; in.Kind == models.SupplyNewStore && !fresh || in.Kind == models.SupplyExtra && fresh && stores[i].GroupID == 0 {
		return models.SupplyRequest{}, services.ErrConflict
	}
	r := models.SupplyRequest{StoreID: store.String(), Kind: in.Kind, From: m.today, To: in.To, Deliver: in.Deliver}
	r.Dates[models.SupplyNew] = m.today
	if in.Kind == models.SupplyNewStore {
		c, err := s.storage.SupplyCatalog(ctx)
		if err != nil {
			return r, services.PersonnelError(err)
		}
		for _, v := range c.Items {
			if v.Active && v.Kit > 0 {
				r.Lines = append(r.Lines, models.SupplyLine{ItemID: v.ID, Ordered: v.Kit})
			}
		}
	}
	note(&r, m, w, "Создана вручную: "+kindNames[in.Kind])
	id, err := s.storage.AddSupplyRequest(ctx, r)
	if err != nil {
		return r, services.PersonnelError(err)
	}
	return s.one(ctx, id, m.today)
}

// SetLine changes a line in the card: ordered in a new request out of the schedule, to ship in a filled one, shipped in
// the picking. Add adds a position the store did not order, a pack of it.
func (s *Service) SetLine(ctx context.Context, id int64, in models.SupplyLineInput) (models.SupplyRequest, error) {
	if in.Value < 0 || in.Value > maxQuantity {
		return models.SupplyRequest{}, services.ErrInvalid
	}
	m := s.moment()
	return s.change(ctx, id, m, func(r *models.SupplyRequest, c models.SupplyCatalog) error {
		own := r.Status == models.SupplyNew && r.Kind != ""
		if !own && r.Status != models.SupplySubmitted && r.Status != models.SupplyPicking {
			return services.ErrConflict
		}
		item, ok := c.Item(in.ItemID)
		if !ok {
			return services.ErrInvalid
		}
		l := r.Line(in.ItemID)
		v := in.Value
		if in.Add {
			if !item.Active {
				return services.ErrInvalid
			}
			if l != nil && (l.Ordered > 0 || l.ToShip > 0) {
				return services.ErrConflict
			}
			v = item.Pack
			if l == nil {
				r.Lines = append(r.Lines, models.SupplyLine{ItemID: item.ID})
				l = &r.Lines[len(r.Lines)-1]
			}
			if !own {
				l.ToShip = v
			}
		}
		if l == nil {
			return services.ErrInvalid
		}
		switch {
		case own:
			l.Ordered = Quantity(item, v, true)
		case r.Status == models.SupplySubmitted:
			l.ToShip = v
		default:
			l.Shipped = &v
			// More than the picker had to gather: the need follows, his mark stays.
			if l.Needed != nil && *l.Needed < v {
				l.Needed = &v
			}
		}
		return nil
	})
}

// Submit fills a request out of the schedule for the store.
func (s *Service) Submit(ctx context.Context, id, user int64) (models.SupplyRequest, error) {
	w, err := s.office(ctx, user)
	if err != nil {
		return models.SupplyRequest{}, err
	}
	m := s.moment()
	return s.change(ctx, id, m, func(r *models.SupplyRequest, c models.SupplyCatalog) error {
		if r.Status != models.SupplyNew || r.Kind == "" {
			return services.ErrConflict
		}
		return submit(r, c, false, m, w, "Оформлена центральным офисом")
	})
}

// Next takes the requests of a status to the next one: into the picking (from 1) or shipped (from 2). A request no
// longer in the status is a conflict, all stay then.
func (s *Service) Next(ctx context.Context, ids []int64, from int, user int64) error {
	if len(ids) == 0 || len(ids) > maxIDs || from != models.SupplySubmitted && from != models.SupplyPicking {
		return services.ErrInvalid
	}
	w, err := s.office(ctx, user)
	if err != nil {
		return err
	}
	m := s.moment()
	return services.PersonnelError(s.storage.UpdateSupplyRequests(ctx, ids, m.today, func(r *models.SupplyRequest, _ models.SupplyCatalog) error {
		if r.Status != from {
			return services.ErrConflict
		}
		if from == models.SupplySubmitted {
			move(r, models.SupplyPicking, m, w, "Взята на комплектацию")
			return nil
		}
		if !anyShipped(r) {
			return services.ErrInvalid
		}
		move(r, models.SupplyShipped, m, w, "Отгружена")
		return nil
	}))
}
func anyShipped(r *models.SupplyRequest) bool {
	return slices.ContainsFunc(r.Lines, func(l models.SupplyLine) bool { return l.Shipped != nil && *l.Shipped > 0 })
}

// Back returns a request a step back: from the picking or shipped, before the store receives it.
func (s *Service) Back(ctx context.Context, id, user int64) (models.SupplyRequest, error) {
	w, err := s.office(ctx, user)
	if err != nil {
		return models.SupplyRequest{}, err
	}
	m := s.moment()
	return s.change(ctx, id, m, func(r *models.SupplyRequest, _ models.SupplyCatalog) error {
		switch r.Status {
		case models.SupplyPicking:
			move(r, models.SupplySubmitted, m, w, "Возвращена в «Оформлена магазином»")
		case models.SupplyShipped:
			move(r, models.SupplyPicking, m, w, "Отгрузка отменена")
		default:
			return services.ErrConflict
		}
		return nil
	})
}

// Return gives a request back to the store to correct: the reason, the last day; the corrections of the office go.
func (s *Service) Return(ctx context.Context, id int64, reason, until string, user int64) (models.SupplyRequest, error) {
	m := s.moment()
	if _, ok := day(until); !ok || until < m.today || !text(&reason, maxReason, true) {
		return models.SupplyRequest{}, services.ErrInvalid
	}
	w, err := s.office(ctx, user)
	if err != nil {
		return models.SupplyRequest{}, err
	}
	return s.change(ctx, id, m, func(r *models.SupplyRequest, _ models.SupplyCatalog) error {
		if r.Status != models.SupplySubmitted && r.Status != models.SupplyPicking {
			return services.ErrConflict
		}
		reopen(r)
		move(r, models.SupplyNew, m, w, "Возвращена на исправление: "+reason)
		r.Extended, r.Reason = until, reason
		return nil
	})
}

// reopen leaves in a request what the store asked for: the lines added by the office and its corrections go.
func reopen(r *models.SupplyRequest) {
	r.Lines = slices.DeleteFunc(r.Lines, func(l models.SupplyLine) bool { return l.Ordered == 0 && l.Rest == nil })
	for i := range r.Lines {
		r.Lines[i].ToShip = 0
	}
}

// Extend lets the store fill the request till the day.
func (s *Service) Extend(ctx context.Context, id int64, until string, user int64) (models.SupplyRequest, error) {
	m := s.moment()
	if _, ok := day(until); !ok || until < m.today {
		return models.SupplyRequest{}, services.ErrInvalid
	}
	w, err := s.office(ctx, user)
	if err != nil {
		return models.SupplyRequest{}, err
	}
	return s.change(ctx, id, m, func(r *models.SupplyRequest, _ models.SupplyCatalog) error {
		if r.Status != models.SupplyNew {
			return services.ErrConflict
		}
		r.Extended = until
		note(r, m, w, "Срок заявки продлён до "+short(until))
		return nil
	})
}

// Delete removes a new request out of the schedule.
func (s *Service) Delete(ctx context.Context, id int64) error {
	return services.PersonnelError(s.storage.DeleteSupplyRequest(ctx, id))
}

/* ---------- the store ---------- */

// Store is the requests of a store on its tile: the unfinished ones (the most urgent first) or, when there are none, the
// one received lately.
func (s *Service) Store(ctx context.Context, store string) (models.SupplyStoreView, error) {
	id, err := uuid.Parse(store)
	if err != nil {
		return models.SupplyStoreView{}, services.ErrInvalid
	}
	today := s.moment().today
	list, err := s.storage.SupplyRequests(ctx, models.SupplyFilter{StoreID: id.String(), Since: addDays(today, -keepReceived), Lines: true}, today)
	if err != nil {
		return models.SupplyStoreView{}, services.PersonnelError(err)
	}
	out := models.SupplyStoreView{Today: today, SupplyCatalog: models.SupplyCatalog{Categories: []models.SupplyCategory{}, Items: []models.SupplyItem{}}, Requests: Actual(list, today)}
	if len(out.Requests) == 0 {
		return out, nil
	}
	for i, r := range out.Requests {
		if canFill(r, today) {
			if out.Requests[i].Previous, err = s.storage.SupplyPrevious(ctx, r.StoreID, r.From); err != nil {
				return out, services.PersonnelError(err)
			}
		}
	}
	out.SupplyCatalog, err = s.storage.SupplyCatalog(ctx)
	return out, services.PersonnelError(err)
}

// Actual chooses the requests of the tile and puts the most urgent first.
func Actual(list []models.SupplyRequest, today string) []models.SupplyRequest {
	out := []models.SupplyRequest{}
	var received *models.SupplyRequest
	for i, r := range list {
		switch {
		case r.Status == models.SupplyReceived:
			if r.Dates[models.SupplyReceived] >= addDays(today, -keepReceived) && (received == nil || received.Dates[models.SupplyReceived] < r.Dates[models.SupplyReceived]) {
				received = &list[i]
			}
		case r.Status > models.SupplyNew, canFill(r, today), !r.Gone && r.From[:7] == today[:7]:
			out = append(out, r)
		}
	}
	if len(out) == 0 && received != nil {
		return []models.SupplyRequest{*received}
	}
	rank := func(r models.SupplyRequest) int {
		switch {
		case canFill(r, today):
			return 0
		case r.Status == models.SupplyNew:
			return 4
		}
		return 4 - r.Status
	}
	slices.SortStableFunc(out, func(a, b models.SupplyRequest) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		if a.Deadline() < b.Deadline() {
			return -1
		}
		if a.Deadline() > b.Deadline() {
			return 1
		}
		return int(a.ID - b.ID)
	})
	return out
}

// store runs a change of the store on its own request.
func (s *Service) store(ctx context.Context, id int64, store string, user int64, m moment, f func(*models.SupplyRequest, models.SupplyCatalog, who) error) (models.SupplyRequest, error) {
	own, err := uuid.Parse(store)
	if err != nil {
		return models.SupplyRequest{}, services.ErrInvalid
	}
	return s.change(ctx, id, m, func(r *models.SupplyRequest, c models.SupplyCatalog) error {
		if r.StoreID != own.String() {
			return services.ErrNotFound
		}
		return f(r, c, who{r.Store, user})
	})
}

// Draft keeps the form while the store fills it; send sends it to the office.
func (s *Service) Draft(ctx context.Context, id int64, in models.SupplyDraft, send bool, user int64) (models.SupplyRequest, error) {
	if !text(&in.Comment, maxComment, false) {
		return models.SupplyRequest{}, services.ErrInvalid
	}
	m := s.moment()
	return s.store(ctx, id, in.StoreID, user, m, func(r *models.SupplyRequest, c models.SupplyCatalog, w who) error {
		if !canFill(*r, m.today) {
			return services.ErrConflict
		}
		if err := fill(r, c, in.Lines); err != nil {
			return err
		}
		r.Comment = in.Comment
		if !send {
			return nil
		}
		return submit(r, c, true, m, w, "Заявка оформлена")
	})
}

// Edit takes a sent request back into the form while the window is open and the picking has not begun.
func (s *Service) Edit(ctx context.Context, id int64, store string, user int64) (models.SupplyRequest, error) {
	m := s.moment()
	return s.store(ctx, id, store, user, m, func(r *models.SupplyRequest, _ models.SupplyCatalog, w who) error {
		if r.Status != models.SupplySubmitted || m.today > r.Deadline() {
			return services.ErrConflict
		}
		reopen(r)
		move(r, models.SupplyNew, m, w, "Магазин изменяет заявку")
		return nil
	})
}

// Accept is the receipt of a shipped request, once and whole: received is the shipped less the lack.
func (s *Service) Accept(ctx context.Context, id int64, in models.SupplyAccept, user int64) (models.SupplyRequest, error) {
	if !text(&in.Comment, maxComment, false) {
		return models.SupplyRequest{}, services.ErrInvalid
	}
	m := s.moment()
	return s.store(ctx, id, in.StoreID, user, m, func(r *models.SupplyRequest, _ models.SupplyCatalog, w who) error {
		if r.Status != models.SupplyShipped {
			return services.ErrConflict
		}
		lacking := 0
		for item := range in.Lack {
			if r.Line(item) == nil {
				return services.ErrInvalid
			}
		}
		text := "Получена полностью"
		got := make([]int, len(r.Lines))
		for i, l := range r.Lines {
			lack := in.Lack[l.ItemID]
			if lack < 0 || lack > l.Leaving() {
				return services.ErrInvalid
			}
			if lack > 0 {
				lacking++
			}
			got[i] = l.Leaving() - lack
		}
		if lacking > 0 {
			text = "Получена, недостача: " + positions(lacking)
		}
		if in.Comment != "" {
			text += ". " + in.Comment
		}
		move(r, models.SupplyReceived, m, w, text)
		for i := range r.Lines {
			r.Lines[i].Received = &got[i]
		}
		return nil
	})
}

/* ---------- the picking ---------- */

const maxBadge = 64

// picker is who gathers, by the badge; without it — the user signed in.
func (s *Service) picker(ctx context.Context, in models.SupplyPicker, user int64) (who, error) {
	if in.Picker == 0 {
		return s.office(ctx, user)
	}
	name, err := s.storage.PickerName(ctx, in.Picker)
	return who{name, in.Picker}, services.PersonnelError(err)
}

// PickerByBadge is the picker who scanned the badge on the device of the warehouse.
func (s *Service) PickerByBadge(ctx context.Context, badge string) (models.SupplyPickerFound, error) {
	badge = strings.TrimSpace(badge)
	if badge == "" || utf8.RuneCountInString(badge) > maxBadge {
		return models.SupplyPickerFound{}, services.ErrInvalid
	}
	v, err := s.storage.PickerByBadge(ctx, badge)
	return v, services.PersonnelError(err)
}

// gatheredToday: a request gathered on the screen of the picking today may be corrected till the store receives it.
func gatheredToday(r models.SupplyRequest, today string) bool {
	return r.Status == models.SupplyShipped && r.PickedBy != "" && r.Dates[models.SupplyShipped] == today
}

// Queue is the requests to gather and the ones gathered today.
func (s *Service) Queue(ctx context.Context) (models.SupplyStoreView, error) {
	today := s.moment().today
	out := models.SupplyStoreView{Today: today}
	var err error
	if out.Requests, err = s.storage.SupplyRequests(ctx, models.SupplyFilter{Queue: true, Lines: true}, today); err != nil {
		return out, services.PersonnelError(err)
	}
	out.SupplyCatalog, err = s.storage.SupplyCatalog(ctx)
	return out, services.PersonnelError(err)
}

// Find tells the status of a scanned request.
func (s *Service) Find(ctx context.Context, id int64) (models.SupplyFound, error) {
	if id <= 0 {
		return models.SupplyFound{}, services.ErrInvalid
	}
	list, err := s.storage.SupplyRequests(ctx, models.SupplyFilter{IDs: []int64{id}}, s.moment().today)
	if err != nil {
		return models.SupplyFound{}, services.PersonnelError(err)
	}
	if len(list) == 0 {
		return models.SupplyFound{}, services.ErrNotFound
	}
	return models.SupplyFound{ID: id, Status: list[0].Status}, nil
}

// Mark is a mark of the picker on a line: gathered all or less, or the mark taken off. The first mark takes the request
// into the picking.
func (s *Service) Mark(ctx context.Context, id, item int64, in models.SupplyMark, user int64) (models.SupplyRequest, error) {
	w, err := s.picker(ctx, in.SupplyPicker, user)
	if err != nil {
		return models.SupplyRequest{}, err
	}
	m := s.moment()
	return s.change(ctx, id, m, func(r *models.SupplyRequest, _ models.SupplyCatalog) error {
		if r.Status != models.SupplySubmitted && r.Status != models.SupplyPicking {
			return services.ErrConflict
		}
		l := r.Line(item)
		if l == nil || !l.Picked && l.Leaving() == 0 {
			return services.ErrInvalid
		}
		if !in.Picked {
			if l.Picked {
				l.Shipped, l.Needed, l.Picked = l.Needed, nil, false
			}
			return nil
		}
		need := l.Leaving()
		if l.Picked && l.Needed != nil {
			need = *l.Needed
		}
		if in.Quantity < 0 || in.Quantity > need {
			return services.ErrInvalid
		}
		if r.Status == models.SupplySubmitted {
			move(r, models.SupplyPicking, m, w, "Взята на комплектацию")
		}
		got := in.Quantity
		l.Shipped, l.Needed, l.Picked = &got, &need, true
		return nil
	})
}

// Ship sends a request gathered whole: every line is marked, something is shipped.
func (s *Service) Ship(ctx context.Context, id int64, in models.SupplyPicker, user int64) (models.SupplyRequest, error) {
	w, err := s.picker(ctx, in, user)
	if err != nil {
		return models.SupplyRequest{}, err
	}
	m := s.moment()
	return s.change(ctx, id, m, func(r *models.SupplyRequest, _ models.SupplyCatalog) error {
		if r.Status != models.SupplyPicking {
			return services.ErrConflict
		}
		lacking := 0
		for _, l := range r.Lines {
			if !l.Picked && l.Leaving() > 0 {
				return services.ErrConflict
			}
			if l.Picked && l.Needed != nil && l.Leaving() < *l.Needed {
				lacking++
			}
		}
		if !anyShipped(r) {
			return services.ErrInvalid
		}
		text := "Собрана и отгружена"
		if lacking > 0 {
			text += ", не хватает: " + positions(lacking)
		}
		move(r, models.SupplyShipped, m, w, text)
		r.PickedBy, r.PickedAt = w.name, m.stamp
		return nil
	})
}

// Undo opens a request gathered today again, with its marks.
func (s *Service) Undo(ctx context.Context, id int64, in models.SupplyPicker, user int64) (models.SupplyRequest, error) {
	w, err := s.picker(ctx, in, user)
	if err != nil {
		return models.SupplyRequest{}, err
	}
	m := s.moment()
	return s.change(ctx, id, m, func(r *models.SupplyRequest, _ models.SupplyCatalog) error {
		if !gatheredToday(*r, m.today) {
			return services.ErrConflict
		}
		move(r, models.SupplyPicking, m, w, "Отгрузка отменена, сборка продолжена")
		return nil
	})
}
