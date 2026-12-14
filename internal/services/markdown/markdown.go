// Package markdown manages markdowns (уценка): stores send batches of products for markdown, a batch is approved
// automatically AutoApproveAfter after it is sent with the AutoDiscount, the store finishes it. The store is not told
// that the approval is automatic: the API gives neither its time nor who approved.
package markdown

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/services"
	"rms/internal/services/returnrequest"
)

const (
	maxQuantity     = 99999
	maxShelfLife    = 20
	maxComment      = 1000
	MaxPhotoBytes   = 8 << 20
	maxBarcodeChars = 64
	maxMarkChars    = 300
	maxDocument     = 100
	maxSend         = 500
)

// A marking code as the site sends it: (01)GTIN(21)serial and the rest (the crypto tail).
var markPattern = regexp.MustCompile(`^\(01\)\d{14}\(21\).+`)

// A pending position is approved automatically this long after it is sent, with this discount (%).
const (
	AutoApproveAfter = 20 * time.Minute
	AutoDiscount     = 30
)

// ErrPhotosUnavailable: RMS has no object storage configured, photos cannot be stored or read.
var ErrPhotosUnavailable = errors.New("photo storage is not configured")

type Storage interface {
	Markdowns(context.Context, string, string, string) ([]models.Markdown, error)
	Markdown(context.Context, int64, string) (models.Markdown, error)
	MarkdownProduct(context.Context, string, []string, string) (models.MarkdownProduct, string, error)
	AddMarkdown(context.Context, models.MarkdownInput, int64, string) (int64, error)
	FinishMarkdown(context.Context, int64, int64, string) error
	WithdrawMarkdown(context.Context, int64, int64, string) error
	ApproveDueMarkdowns(context.Context, time.Duration, int, string) (int64, error)
	MarkdownPending(context.Context, int64) error
	AddMarkdownPhoto(context.Context, models.MarkdownPhoto, int64, string) error
	MarkdownPhoto(context.Context, string) (models.MarkdownPhoto, error)
	SendMarkdownReturns(context.Context, string, []int64, models.ReturnRequest, models.Message, int64, string) error
	WriteOffMarkdowns(context.Context, string, []int64, string, int64, string) error
	SetMarkdownDocument(context.Context, int64, string) error
}

// Objects stores and reads photos (the S3 storage of the files service).
type Objects interface {
	Ensure(context.Context, string, []byte) error
	Open(context.Context, string) (io.ReadCloser, error)
}

type Service struct {
	storage  Storage
	objects  Objects
	timezone string
}

// New makes the service; objects may be nil when no object storage is configured.
func New(s Storage, objects Objects, timezone string) *Service {
	return &Service{storage: s, objects: objects, timezone: timezone}
}

func (s *Service) today() time.Time {
	loc, err := time.LoadLocation(s.timezone)
	if err != nil {
		loc = time.Local
	}
	now := time.Now().In(loc)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}
func canonicalID(v string) (string, bool) {
	id, err := uuid.Parse(v)
	return id.String(), err == nil && id != uuid.Nil
}
func date(v string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", v)
	return t, err == nil
}

// validKind: the kind of a request of a store, a markdown when empty.
func validKind(kind string) (string, bool) {
	switch kind {
	case "":
		return models.RequestMarkdown, true
	case models.RequestMarkdown, models.RequestReturn, models.RequestWriteOff:
		return kind, true
	}
	return "", false
}

// StoreMarkdowns lists the requests of a kind (markdowns by default) of a store as the store sees them.
func (s *Service) StoreMarkdowns(ctx context.Context, store, kind string) ([]models.Markdown, error) {
	id, ok := canonicalID(store)
	kind, okKind := validKind(kind)
	if !ok || !okKind {
		return nil, services.ErrInvalid
	}
	v, e := s.storage.Markdowns(ctx, id, kind, s.timezone)
	return v, services.PersonnelError(e)
}

// ApproveDue approves the positions pending for AutoApproveAfter with the AutoDiscount (the scheduler job).
func (s *Service) ApproveDue(ctx context.Context) (int64, error) {
	return s.storage.ApproveDueMarkdowns(ctx, AutoApproveAfter, AutoDiscount, s.timezone)
}

// Product finds a product by a scanned barcode with the quantity the scan adds: the weight of a weighed barcode,
// 1 for a piece product, 0 for a weighed product scanned by another barcode (the weight is entered by hand).
func (s *Service) Product(ctx context.Context, store, barcode string) (models.MarkdownProduct, error) {
	id, ok := canonicalID(store)
	barcode = strings.TrimSpace(barcode)
	if !ok || barcode == "" || len(barcode) > maxBarcodeChars {
		return models.MarkdownProduct{}, services.ErrInvalid
	}
	codes, weight := services.BarcodeCandidates(barcode)
	v, found, e := s.storage.MarkdownProduct(ctx, id, codes, s.timezone)
	if e != nil {
		return v, services.PersonnelError(e)
	}
	switch {
	case found != barcode:
		v.Quantity = weight
	case v.IsWeight:
		v.Quantity = 0
	default:
		v.Quantity = 1
	}
	return v, nil
}

// Add sends a batch for approval: a markdown, a return or a write-off. The production date is not in the future, the
// expiry date is after it; the expiry date of a markdown is not passed (an expired product is written off or returned).
func (s *Service) Add(ctx context.Context, in models.MarkdownInput, user int64) (models.Markdown, error) {
	kind, okKind := validKind(in.Kind)
	in.Kind = kind
	store, ok := canonicalID(in.StoreID)
	product, okProduct := canonicalID(in.ProductID)
	produced, okProduced := date(in.Produced)
	expires, okExpires := date(in.Expires)
	in.ShelfLife, in.Comment = strings.TrimSpace(in.ShelfLife), strings.TrimSpace(in.Comment)
	today := s.today()
	if !ok || !okKind || !okProduct || !okProduced || !okExpires || user <= 0 || produced.After(today) || !expires.After(produced) ||
		(kind == models.RequestMarkdown && expires.Before(today)) ||
		!(in.Quantity > 0) || in.Quantity > maxQuantity || math.Abs(in.Quantity*1000-math.Round(in.Quantity*1000)) > 1e-6 ||
		utf8.RuneCountInString(in.ShelfLife) > maxShelfLife || utf8.RuneCountInString(in.Comment) > maxComment {
		return models.Markdown{}, services.ErrInvalid
	}
	if marks, ok := validMarks(in.Marks, in.Quantity); ok {
		in.Marks = marks
	} else {
		return models.Markdown{}, services.ErrInvalid
	}
	in.StoreID, in.ProductID = store, product
	id, e := s.storage.AddMarkdown(ctx, in, user, s.timezone)
	if e != nil {
		return models.Markdown{}, services.PersonnelError(e)
	}
	v, e := s.storage.Markdown(ctx, id, s.timezone)
	return v, services.PersonnelError(e)
}

// validMarks checks the marking codes of a request: none, or one per unit (a whole quantity), each of the form of a
// marking code and not repeated; RMS tells whether the product must have them.
func validMarks(marks []string, quantity float64) ([]string, bool) {
	if len(marks) == 0 {
		return nil, true
	}
	if float64(len(marks)) != quantity {
		return nil, false
	}
	seen := make(map[string]bool, len(marks))
	out := make([]string, 0, len(marks))
	for _, v := range marks {
		v = strings.TrimSpace(v)
		if len(v) > maxMarkChars || !markPattern.MatchString(v) || seen[v] {
			return nil, false
		}
		seen[v] = true
		out = append(out, v)
	}
	return out, true
}

// Withdraw is set by the store on a request still waiting for approval: nobody decides it then; another status is a
// conflict.
func (s *Service) Withdraw(ctx context.Context, id, user int64) error {
	if id <= 0 || user <= 0 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.WithdrawMarkdown(ctx, id, user, s.timezone))
}

// Finish is set by the store on a pending or approved position; another status is a conflict.
func (s *Service) Finish(ctx context.Context, id, user int64) error {
	if id <= 0 || user <= 0 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.FinishMarkdown(ctx, id, user, s.timezone))
}

// validIDs: the requests sent at once, each once.
func validIDs(ids []int64) bool {
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return len(ids) > 0 && len(ids) <= maxSend
}

// Send sends the approved returns of a store to 1C as one return request (the lines of a product are joined) or writes
// off its approved write-offs with their document. A request not approved (decided or sent meanwhile) is a conflict.
func (s *Service) Send(ctx context.Context, in models.GoodsSend, user int64) error {
	store, ok := canonicalID(in.StoreID)
	in.Document = strings.TrimSpace(in.Document)
	if !ok || user <= 0 || !validIDs(in.IDs) || utf8.RuneCountInString(in.Document) > maxDocument {
		return services.ErrInvalid
	}
	switch in.Kind {
	case models.RequestWriteOff:
		return services.PersonnelError(s.storage.WriteOffMarkdowns(ctx, store, in.IDs, in.Document, user, s.timezone))
	case models.RequestReturn:
	default:
		return services.ErrInvalid
	}
	seller, err := uuid.Parse(in.Seller)
	if err != nil || seller == uuid.Nil {
		return services.ErrInvalid
	}
	r := models.ReturnRequest{ID: uuid.New(), StoreID: uuid.MustParse(store), Seller: seller, Manager: user, Date: time.Now(), Status: models.ReturnNew}
	lines := map[uuid.UUID]int{}
	for _, id := range in.IDs {
		v, e := s.storage.Markdown(ctx, id, s.timezone)
		if e != nil {
			return services.PersonnelError(e)
		}
		if v.StoreID != store || v.Kind != models.RequestReturn || v.Status != "approved" {
			return services.ErrConflict
		}
		product := uuid.MustParse(v.ProductID)
		i, found := lines[product]
		if !found {
			i = len(r.Items)
			lines[product] = i
			r.Items = append(r.Items, models.ReturnItem{Line: int16(i + 1), ProductID: product})
		}
		r.Items[i].Amount = math.Round((r.Items[i].Amount+v.Quantity)*1000) / 1000
		r.Items[i].Marks = append(r.Items[i].Marks, v.Marks...)
	}
	r.ItemCount = len(r.Items)
	payload, err := json.Marshal(models.ReturnCommand{ID: r.ID, StoreID: r.StoreID})
	if err != nil {
		return err
	}
	return services.PersonnelError(s.storage.SendMarkdownReturns(ctx, store, in.IDs, r, models.Message{Handler: returnrequest.Handler, Payload: payload}, user, s.timezone))
}

// SetDocument changes the document of a write-off written off.
func (s *Service) SetDocument(ctx context.Context, id int64, document string) error {
	document = strings.TrimSpace(document)
	if id <= 0 || utf8.RuneCountInString(document) > maxDocument {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.SetMarkdownDocument(ctx, id, document))
}

// photoType is the type of an image the store may attach: JPEG, PNG or WebP by its content.
func photoType(content []byte) string {
	switch t := http.DetectContentType(content); t {
	case "image/jpeg", "image/png", "image/webp":
		return t
	}
	return ""
}

// AddPhoto stores a photo of a pending position in S3 (markdowns/<position>/<photo>-<sha256>) and records it.
func (s *Service) AddPhoto(ctx context.Context, id int64, content []byte, user int64) (string, error) {
	if s.objects == nil {
		return "", ErrPhotosUnavailable
	}
	kind := photoType(content)
	if id <= 0 || user <= 0 || len(content) == 0 || len(content) > MaxPhotoBytes || kind == "" {
		return "", services.ErrInvalid
	}
	if e := s.storage.MarkdownPending(ctx, id); e != nil {
		return "", services.PersonnelError(e)
	}
	photo := uuid.New().String()
	sum := sha256.Sum256(content)
	key := "markdowns/" + strconv.FormatInt(id, 10) + "/" + photo + "-" + hex.EncodeToString(sum[:])
	if e := s.objects.Ensure(ctx, key, content); e != nil {
		return "", e
	}
	e := s.storage.AddMarkdownPhoto(ctx, models.MarkdownPhoto{ID: photo, MarkdownID: id, Key: key, ContentType: kind, Size: len(content)}, user, s.timezone)
	return photo, services.PersonnelError(e)
}

// Photo opens a stored photo with its type.
func (s *Service) Photo(ctx context.Context, id string) (string, io.ReadCloser, error) {
	if s.objects == nil {
		return "", nil, ErrPhotosUnavailable
	}
	photoID, ok := canonicalID(id)
	if !ok {
		return "", nil, services.ErrInvalid
	}
	p, e := s.storage.MarkdownPhoto(ctx, photoID)
	if e != nil {
		return "", nil, services.PersonnelError(e)
	}
	body, e := s.objects.Open(ctx, p.Key)
	return p.ContentType, body, e
}
