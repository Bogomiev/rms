// Package photoreport is «Фотоотчёты»: a store takes photos of its equipment and areas by the task «Фотоотчёт», the
// territorial manager accepts the report or asks to take some photos again. What is to be shot is in items.go.
package photoreport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type Storage interface {
	PhotoStores(ctx context.Context, day, store string) ([]models.PhotoStore, error)
	PhotoUnits(ctx context.Context, store string) ([]models.PhotoUnit, error)
	PhotoAreas(context.Context) ([]models.PhotoArea, error)
	PhotoAreaStores(ctx context.Context, store string) ([]models.PhotoAreaStore, error)
	SavePhotoArea(ctx context.Context, id int64, in models.PhotoAreaInput, user int64) (int64, error)
	DeletePhotoArea(context.Context, int64) error
	SetPhotoAreaStores(context.Context, []models.PhotoAreaStore) error
	PhotoTaskStores(ctx context.Context, day, store string) ([]string, error)
	PhotoDays(ctx context.Context, since, till string) ([]string, error)
	EnsurePhotoReport(ctx context.Context, store, day, due string) error
	PhotoReportsOf(ctx context.Context, day string) ([]models.PhotoReport, error)
	PhotoReport(context.Context, int64) (models.PhotoReport, error)
	StorePhotoReports(ctx context.Context, store, day, since string) ([]models.PhotoReport, error)
	EarlierPhotoReports(ctx context.Context, store, day string, limit int) ([]models.PhotoReport, error)
	UpdatePhotoReport(ctx context.Context, id, user int64, change func(*models.PhotoReport) error) (models.PhotoReport, error)
	AddPhotoShot(ctx context.Context, report int64, v models.PhotoShot, user int64, allow func(models.PhotoReport) error) error
	DeletePhotoShot(ctx context.Context, report int64, shot string, allow func(models.PhotoReport) error) error
	PhotoShot(context.Context, string) (models.PhotoShot, error)
}

// Objects is the S3 storage of the photos.
type Objects interface {
	Ensure(context.Context, string, []byte) error
	Open(context.Context, string) (io.ReadCloser, error)
}

// ErrPhotosUnavailable: RMS has no object storage configured, photos cannot be stored or read.
var ErrPhotosUnavailable = errors.New("photo storage is not configured")

const (
	// MaxPhotoBytes is the largest photo (the site makes it at most 1600 pixels wide).
	MaxPhotoBytes = 8 << 20
	// historyDays are the days of the task to choose, retakeDays — how long a store sees what to take again.
	historyDays = 62
	retakeDays  = 31
	// earlier is how many reports before give the previous photos.
	earlier      = 4
	thumbs       = 4
	maxFrame     = 29
	maxFrames    = 6
	maxText      = 300
	maxAreaName  = 60
	maxAreaHint  = 500
	maxAreas     = 100
	maxChanges   = 10000
	maxDistance  = 50
	usualDue     = 12 * 60 // the reports are due by noon
	dueAfterOpen = 120     // a store that opens later has two hours
	minute       = "2006-01-02T15:04"
)

type Service struct {
	storage  Storage
	objects  Objects
	timezone string
	clock    func() time.Time
}

func New(s Storage, objects Objects, timezone string) *Service {
	return &Service{storage: s, objects: objects, timezone: timezone, clock: time.Now}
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
	return *v != "" && utf8.RuneCountInString(*v) <= limit
}
func canonical(v string) (string, bool) {
	id, err := uuid.Parse(v)
	return id.String(), err == nil && id != uuid.Nil
}

// Day is the reports of the day («» — today, or the last day of the task when there is none today).
func (s *Service) Day(ctx context.Context, day string) (models.PhotoDay, error) {
	now := s.now()
	today := now.Format(time.DateOnly)
	out := models.PhotoDay{Now: now.Format(minute), Day: day, Rows: []models.PhotoRow{}}
	var err error
	if out.Days, err = s.storage.PhotoDays(ctx, now.AddDate(0, 0, -historyDays).Format(time.DateOnly), today); err != nil {
		return out, services.PersonnelError(err)
	}
	if day == "" {
		out.Day = today
		if len(out.Days) > 0 {
			out.Day = out.Days[0]
		}
	}
	if _, err = time.Parse(time.DateOnly, out.Day); err != nil {
		return out, services.ErrInvalid
	}
	given, err := s.storage.PhotoTaskStores(ctx, out.Day, "")
	if err != nil {
		return out, services.PersonnelError(err)
	}
	reports, err := s.storage.PhotoReportsOf(ctx, out.Day)
	if err != nil {
		return out, services.PersonnelError(err)
	}
	items, stores, err := s.items(ctx, out.Day, "")
	if err != nil {
		return out, err
	}
	byStore := map[string]*models.PhotoReport{}
	for i := range reports {
		byStore[reports[i].StoreID] = &reports[i]
	}
	for _, store := range stores {
		r := byStore[store.ID]
		if !slices.Contains(given, store.ID) && (r == nil || r.Status == models.PhotoDraft) {
			continue
		}
		row := models.PhotoRow{Store: store, Status: models.PhotoDraft, Due: due(store, out.Day), Objects: len(items[store.ID]), Thumbs: []string{}}
		if r != nil {
			fill(&row, r, items[store.ID])
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

// fill tells the report in a row; items — what the store shoots by the settings, used till the report is sent.
func fill(row *models.PhotoRow, r *models.PhotoReport, items []models.PhotoItem) {
	if r.Status == models.PhotoDraft {
		r.Items = items
	}
	row.ID, row.Status, row.Due, row.SentAt, row.RedoneAt, row.Late, row.Objects = r.ID, r.Status, r.Due, r.SentAt, r.RedoneAt, r.Late, len(r.Items)
	for _, item := range r.Items {
		if shot(r, item) {
			row.Ready++
		}
	}
	shots := current(r)
	row.Shots = len(shots)
	for _, v := range shots {
		if v.Object == models.PhotoProblem {
			row.Problems++
		}
		if len(row.Thumbs) < thumbs {
			row.Thumbs = append(row.Thumbs, v.ID)
		}
	}
	for _, v := range r.Remarks {
		if v.Round == r.Round {
			row.Remarks++
		}
	}
}

// current is the last photo of every frame, in the order of the objects.
func current(r *models.PhotoReport) []models.PhotoShot {
	place := map[string]int{models.PhotoProblem: len(r.Items)}
	for i, item := range r.Items {
		place[item.ID] = i
	}
	last := map[string]models.PhotoShot{}
	for _, v := range r.Shots {
		if _, ok := place[v.Object]; !ok {
			continue
		}
		key := v.Object + "/" + strconv.Itoa(v.Frame)
		if was, ok := last[key]; !ok || was.Round < v.Round {
			last[key] = v
		}
	}
	out := make([]models.PhotoShot, 0, len(last))
	for _, v := range last {
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b models.PhotoShot) int {
		if a.Object != b.Object {
			return place[a.Object] - place[b.Object]
		}
		return a.Frame - b.Frame
	})
	return out
}

func has(r *models.PhotoReport, object string, frame, round int) bool {
	return slices.ContainsFunc(r.Shots, func(v models.PhotoShot) bool {
		return v.Object == object && v.Frame == frame && (round < 0 || v.Round == round)
	})
}

// shot tells whether the object has all its photos or the reason why it has none.
func shot(r *models.PhotoReport, item models.PhotoItem) bool {
	if r.Skipped[item.ID] != "" {
		return true
	}
	for frame := range item.Frames {
		if !has(r, item.ID, frame, -1) {
			return false
		}
	}
	return true
}

// due is when the report of the store is to be sent: by noon, or two hours after a store that opens later.
func due(store models.PhotoStore, day string) string {
	at := usualDue
	if t, err := time.Parse("15:04", store.Opens); err == nil && !store.DayOff && t.Hour()*60+t.Minute() >= usualDue {
		at = min(t.Hour()*60+t.Minute()+dueAfterOpen, 24*60-1)
	}
	return day + "T" + time.Date(0, 1, 1, at/60, at%60, 0, 0, time.UTC).Format("15:04")
}

// withItems gives a report being shot what is to be shot by the settings now.
func (s *Service) withItems(ctx context.Context, list []models.PhotoReport) error {
	for i := range list {
		if list[i].Status != models.PhotoDraft {
			continue
		}
		items, _, err := s.items(ctx, list[i].Day, list[i].StoreID)
		if err != nil {
			return err
		}
		list[i].Items = items[list[i].StoreID]
		if list[i].Items == nil {
			list[i].Items = []models.PhotoItem{}
		}
	}
	return nil
}

// Report is the report with the same photos of the reports before.
func (s *Service) Report(ctx context.Context, id int64) (models.PhotoReportView, error) {
	out := models.PhotoReportView{Previous: []models.PhotoPrevious{}}
	if id <= 0 {
		return out, services.ErrInvalid
	}
	v, err := s.storage.PhotoReport(ctx, id)
	if err != nil {
		return out, services.PersonnelError(err)
	}
	list := []models.PhotoReport{v}
	if err = s.withItems(ctx, list); err != nil {
		return out, err
	}
	out.PhotoReport = list[0]
	before, err := s.storage.EarlierPhotoReports(ctx, v.StoreID, v.Day, earlier)
	if err != nil {
		return out, services.PersonnelError(err)
	}
	for i := range before {
		r := &before[i]
		for _, shot := range current(r) {
			if shot.Object == models.PhotoProblem {
				continue
			}
			p := models.PhotoPrevious{Object: shot.Object, Frame: shot.Frame, ID: shot.ID, Day: r.Day}
			for _, remark := range r.Remarks {
				if remark.Object == shot.Object && remark.Frame == shot.Frame && remark.Round == shot.Round+1 && !remark.Extra {
					p.Remark = remark.Text
				}
			}
			out.Previous = append(out.Previous, p)
		}
	}
	return out, nil
}

// Check accepts a report sent or asks to take some photos again: every remark names a photo of the report, or one more photo of
// an object, then RMS gives it the next frame. An accepted report may be checked once more.
func (s *Service) Check(ctx context.Context, id int64, in models.PhotoCheck, user int64) (models.PhotoReportView, error) {
	chosen := 0
	for _, v := range []bool{in.Accept, in.Reopen, len(in.Remarks) > 0} {
		if v {
			chosen++
		}
	}
	if id <= 0 || user <= 0 || chosen != 1 || len(in.Remarks) > 200 {
		return models.PhotoReportView{}, services.ErrInvalid
	}
	now := s.now().Format(minute)
	_, err := s.storage.UpdatePhotoReport(ctx, id, user, func(r *models.PhotoReport) error {
		if in.Reopen {
			if r.Status != models.PhotoOK {
				return services.ErrConflict
			}
			r.Status, r.CheckedByID, r.CheckedAt = models.PhotoSent, 0, ""
			return nil
		}
		if r.Status != models.PhotoSent {
			return services.ErrConflict
		}
		r.CheckedByID, r.CheckedAt = user, now
		if in.Accept {
			r.Status = models.PhotoOK
			return nil
		}
		r.Status, r.RetakeAt = models.PhotoRetake, now
		r.Round++
		seen := map[string]bool{}
		for _, v := range in.Remarks {
			at := slices.IndexFunc(r.Items, func(item models.PhotoItem) bool { return item.ID == v.Object })
			if at < 0 || !text(&v.Text, maxText) {
				return services.ErrInvalid
			}
			if v.Extra {
				v.Frame = len(r.Items[at].Frames)
				for has(r, v.Object, v.Frame, -1) {
					v.Frame++
				}
			} else if !has(r, v.Object, v.Frame, -1) {
				return services.ErrInvalid
			}
			key := v.Object + "/" + strconv.Itoa(v.Frame)
			if seen[key] || v.Frame > maxFrame {
				return services.ErrInvalid
			}
			seen[key], v.Round = true, r.Round
			r.Remarks = append(r.Remarks, v)
		}
		return nil
	})
	if err != nil {
		return models.PhotoReportView{}, services.PersonnelError(err)
	}
	return s.Report(ctx, id)
}

// Store is what the store has to do today: the report of the task (made with the first look) and the photos to take again.
func (s *Service) Store(ctx context.Context, store string) (models.PhotoStoreView, error) {
	now := s.now()
	out := models.PhotoStoreView{Now: now.Format(minute), Reports: []models.PhotoReport{}}
	store, ok := canonical(store)
	if !ok {
		return out, services.ErrInvalid
	}
	today := now.Format(time.DateOnly)
	given, err := s.storage.PhotoTaskStores(ctx, today, store)
	if err != nil {
		return out, services.PersonnelError(err)
	}
	if len(given) > 0 {
		stores, err := s.storage.PhotoStores(ctx, today, store)
		if err != nil {
			return out, services.PersonnelError(err)
		}
		if len(stores) > 0 {
			if err = s.storage.EnsurePhotoReport(ctx, store, today, due(stores[0], today)); err != nil {
				return out, services.PersonnelError(err)
			}
		}
	}
	list, err := s.storage.StorePhotoReports(ctx, store, today, now.AddDate(0, 0, -retakeDays).Format(time.DateOnly))
	if err != nil {
		return out, services.PersonnelError(err)
	}
	for _, v := range list {
		// The task was taken back before anything was sent.
		if v.Status != models.PhotoDraft || len(given) > 0 {
			out.Reports = append(out.Reports, v)
		}
	}
	return out, s.withItems(ctx, out.Reports)
}

func (s *Service) one(ctx context.Context, id int64) (models.PhotoReport, error) {
	if id <= 0 {
		return models.PhotoReport{}, services.ErrInvalid
	}
	v, err := s.storage.PhotoReport(ctx, id)
	if err != nil {
		return v, services.PersonnelError(err)
	}
	list := []models.PhotoReport{v}
	err = s.withItems(ctx, list)
	return list[0], err
}

// takes tells whether the report takes a photo of the object and the frame now: any of what is to be shot while it is being
// shot, the photos of the remarks when some are to be taken again.
func takes(r models.PhotoReport, items []models.PhotoItem, object string, frame int) error {
	switch r.Status {
	case models.PhotoDraft:
		if object == models.PhotoProblem || slices.ContainsFunc(items, func(v models.PhotoItem) bool { return v.ID == object }) {
			return nil
		}
		return services.ErrInvalid
	case models.PhotoRetake:
		if slices.ContainsFunc(r.Remarks, func(v models.PhotoRemark) bool {
			return v.Round == r.Round && v.Object == object && v.Frame == frame
		}) {
			return nil
		}
		return services.ErrInvalid
	}
	return services.ErrConflict
}

func photoType(content []byte) string {
	switch t := http.DetectContentType(content); t {
	case "image/jpeg", "image/png", "image/webp":
		return t
	}
	return ""
}

// AddShot keeps a photo in S3 (photo-reports/<report>/<photo>-<sha256>) and puts it into the report. The photo of a problem
// says what is wrong.
func (s *Service) AddShot(ctx context.Context, id int64, in models.PhotoShotInput, user int64) (models.PhotoReport, error) {
	if s.objects == nil {
		return models.PhotoReport{}, ErrPhotosUnavailable
	}
	in.Note = strings.TrimSpace(in.Note)
	kind := photoType(in.Content)
	if user <= 0 || len(in.Content) == 0 || len(in.Content) > MaxPhotoBytes || kind == "" || in.Frame < 0 || in.Frame > maxFrame ||
		utf8.RuneCountInString(in.Note) > maxText || (in.Object == models.PhotoProblem) != (in.Note != "") {
		return models.PhotoReport{}, services.ErrInvalid
	}
	r, err := s.one(ctx, id)
	if err != nil {
		return r, err
	}
	if err = takes(r, r.Items, in.Object, in.Frame); err != nil {
		return r, err
	}
	photo, sum := uuid.New().String(), sha256.Sum256(in.Content)
	v := models.PhotoShot{ID: photo, Object: in.Object, Frame: in.Frame, Note: in.Note, TakenAt: s.now().Format(minute), ContentType: kind, Size: len(in.Content),
		Key: "photo-reports/" + strconv.FormatInt(id, 10) + "/" + photo + "-" + hex.EncodeToString(sum[:])}
	if err = s.objects.Ensure(ctx, v.Key, in.Content); err != nil {
		return r, err
	}
	// The report could have been sent or checked meanwhile.
	if err = s.storage.AddPhotoShot(ctx, id, v, user, func(now models.PhotoReport) error { return takes(now, r.Items, in.Object, in.Frame) }); err != nil {
		return r, services.PersonnelError(err)
	}
	return s.one(ctx, id)
}

// DeleteShot takes a photo back before the report is sent.
func (s *Service) DeleteShot(ctx context.Context, id int64, photo string) (models.PhotoReport, error) {
	photo, ok := canonical(photo)
	if id <= 0 || !ok {
		return models.PhotoReport{}, services.ErrInvalid
	}
	err := s.storage.DeletePhotoShot(ctx, id, photo, func(r models.PhotoReport) error {
		if r.Status != models.PhotoDraft && r.Status != models.PhotoRetake {
			return services.ErrConflict
		}
		return nil
	})
	if err != nil {
		return models.PhotoReport{}, services.PersonnelError(err)
	}
	return s.one(ctx, id)
}

// change changes a report being shot.
func (s *Service) change(ctx context.Context, id, user int64, step func(*models.PhotoReport) error) (models.PhotoReport, error) {
	if id <= 0 || user <= 0 {
		return models.PhotoReport{}, services.ErrInvalid
	}
	if _, err := s.storage.UpdatePhotoReport(ctx, id, user, step); err != nil {
		return models.PhotoReport{}, services.PersonnelError(err)
	}
	return s.one(ctx, id)
}

// Skip keeps why the object cannot be shot; no reason — it will be shot.
func (s *Service) Skip(ctx context.Context, id int64, object, reason string, user int64) (models.PhotoReport, error) {
	r, err := s.one(ctx, id)
	if err != nil {
		return r, err
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > maxText || !slices.ContainsFunc(r.Items, func(v models.PhotoItem) bool { return v.ID == object }) {
		return r, services.ErrInvalid
	}
	return s.change(ctx, id, user, func(r *models.PhotoReport) error {
		if r.Status != models.PhotoDraft {
			return services.ErrConflict
		}
		if reason == "" {
			delete(r.Skipped, object)
		} else {
			r.Skipped[object] = reason
		}
		return nil
	})
}

// Late tells the manager why the report will be late and by when; the due time stays.
func (s *Service) Late(ctx context.Context, id int64, in models.PhotoLate, user int64) (models.PhotoReport, error) {
	if _, err := time.Parse("15:04", in.Till); err != nil || !text(&in.Reason, maxText) {
		return models.PhotoReport{}, services.ErrInvalid
	}
	in.At = s.now().Format(minute)
	return s.change(ctx, id, user, func(r *models.PhotoReport) error {
		if r.Status != models.PhotoDraft {
			return services.ErrConflict
		}
		r.Late = &in
		return nil
	})
}

// Send hands the report over: every object is shot or has the reason, every remark has a new photo. The first sending completes
// the task and keeps what was to be shot.
func (s *Service) Send(ctx context.Context, id int64, employee string, user int64) (models.PhotoReport, error) {
	if !text(&employee, 200) {
		return models.PhotoReport{}, services.ErrInvalid
	}
	seen, err := s.one(ctx, id)
	if err != nil {
		return seen, err
	}
	now := s.now().Format(minute)
	return s.change(ctx, id, user, func(r *models.PhotoReport) error {
		switch r.Status {
		case models.PhotoDraft:
			r.Items = seen.Items
			if len(r.Items) == 0 {
				return services.ErrInvalid
			}
			for _, item := range r.Items {
				if !shot(r, item) {
					return services.ErrInvalid
				}
			}
			r.SentAt = now
		case models.PhotoRetake:
			for _, v := range r.Remarks {
				if v.Round == r.Round && !has(r, v.Object, v.Frame, r.Round) {
					return services.ErrInvalid
				}
			}
			r.RedoneAt = now
		default:
			return services.ErrConflict
		}
		r.Status, r.Employee, r.CheckedByID, r.CheckedAt = models.PhotoSent, employee, 0, ""
		return nil
	})
}

// Photo opens a photo with its type; small — a picture for the lists.
func (s *Service) Photo(ctx context.Context, id string, small bool) (string, io.ReadCloser, error) {
	if s.objects == nil {
		return "", nil, ErrPhotosUnavailable
	}
	id, ok := canonical(id)
	if !ok {
		return "", nil, services.ErrInvalid
	}
	v, err := s.storage.PhotoShot(ctx, id)
	if err != nil {
		return "", nil, services.PersonnelError(err)
	}
	body, err := s.objects.Open(ctx, v.Key)
	if err != nil || !small {
		return v.ContentType, body, err
	}
	defer body.Close()
	content, err := io.ReadAll(io.LimitReader(body, MaxPhotoBytes))
	if err != nil {
		return "", nil, err
	}
	if little, ok := smaller(content); ok {
		return "image/jpeg", io.NopCloser(bytes.NewReader(little)), nil
	}
	return v.ContentType, io.NopCloser(bytes.NewReader(content)), nil
}

func validDistance(v *float64) bool {
	return v == nil || *v >= 0.1 && *v <= maxDistance && math.Abs(*v*10-math.Round(*v*10)) < 1e-6
}
