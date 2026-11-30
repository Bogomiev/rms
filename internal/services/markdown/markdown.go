// Package markdown manages markdowns (уценка): stores send batches of products for markdown, a batch is approved
// automatically AutoApproveAfter after it is sent with the AutoDiscount, the store finishes it. The store is not told
// that the approval is automatic: the API gives neither its time nor who approved.
package markdown

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/services"
)

const (
	maxQuantity     = 99999
	maxShelfLife    = 20
	maxComment      = 1000
	MaxPhotoBytes   = 8 << 20
	maxBarcodeChars = 64
)

// A pending position is approved automatically this long after it is sent, with this discount (%).
const (
	AutoApproveAfter = 20 * time.Minute
	AutoDiscount     = 30
)

// ErrPhotosUnavailable: RMS has no object storage configured, photos cannot be stored or read.
var ErrPhotosUnavailable = errors.New("photo storage is not configured")

type Storage interface {
	Markdowns(context.Context, string, string) ([]models.Markdown, error)
	Markdown(context.Context, int64, string) (models.Markdown, error)
	MarkdownProduct(context.Context, string, []string, string) (models.MarkdownProduct, string, error)
	AddMarkdown(context.Context, models.MarkdownInput, int64, string) (int64, error)
	FinishMarkdown(context.Context, int64, int64, string) error
	ApproveDueMarkdowns(context.Context, time.Duration, int, string) (int64, error)
	MarkdownPending(context.Context, int64) error
	AddMarkdownPhoto(context.Context, models.MarkdownPhoto, int64, string) error
	MarkdownPhoto(context.Context, string) (models.MarkdownPhoto, error)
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

// StoreMarkdowns lists the positions of a store as the store sees them.
func (s *Service) StoreMarkdowns(ctx context.Context, store string) ([]models.Markdown, error) {
	id, ok := canonicalID(store)
	if !ok {
		return nil, services.ErrInvalid
	}
	v, e := s.storage.Markdowns(ctx, id, s.timezone)
	return v, services.PersonnelError(e)
}

// ApproveDue approves the positions pending for AutoApproveAfter with the AutoDiscount (the scheduler job).
func (s *Service) ApproveDue(ctx context.Context) (int64, error) {
	return s.storage.ApproveDueMarkdowns(ctx, AutoApproveAfter, AutoDiscount, s.timezone)
}

// barcodeCandidates are the barcodes to look a scanned code up by. A weighed barcode — EAN-13 starting with 2
// with a valid check digit: 2X PPPPP WWWWW C — is looked up by itself, the 1C template 2_PPPPP00000_ and the PLU
// (with and without leading zeros), and carries the weight in kg (as the store screens parse it).
func barcodeCandidates(code string) ([]string, float64) {
	if len(code) == 13 && code[0] == '2' && strings.Trim(code, "0123456789") == "" && validEAN13(code) {
		plu := code[2:7]
		grams, _ := strconv.Atoi(code[7:12])
		short := strings.TrimLeft(plu, "0")
		if short == "" {
			short = "0"
		}
		return []string{code, "2_" + plu + "00000_", plu, short}, float64(grams) / 1000
	}
	return []string{code}, 0
}
func validEAN13(code string) bool {
	sum := 0
	for i := 0; i < 12; i++ {
		d := int(code[i] - '0')
		if i%2 == 1 {
			d *= 3
		}
		sum += d
	}
	return (10-sum%10)%10 == int(code[12]-'0')
}

// Product finds a product by a scanned barcode with the quantity the scan adds: the weight of a weighed barcode,
// 1 for a piece product, 0 for a weighed product scanned by another barcode (the weight is entered by hand).
func (s *Service) Product(ctx context.Context, store, barcode string) (models.MarkdownProduct, error) {
	id, ok := canonicalID(store)
	barcode = strings.TrimSpace(barcode)
	if !ok || barcode == "" || len(barcode) > maxBarcodeChars {
		return models.MarkdownProduct{}, services.ErrInvalid
	}
	codes, weight := barcodeCandidates(barcode)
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

// Add sends a batch for markdown. The production date is not in the future, the expiry date is after it and not
// passed (an expired product is written off, not marked down).
func (s *Service) Add(ctx context.Context, in models.MarkdownInput, user int64) (models.Markdown, error) {
	store, ok := canonicalID(in.StoreID)
	product, okProduct := canonicalID(in.ProductID)
	produced, okProduced := date(in.Produced)
	expires, okExpires := date(in.Expires)
	in.ShelfLife, in.Comment = strings.TrimSpace(in.ShelfLife), strings.TrimSpace(in.Comment)
	today := s.today()
	if !ok || !okProduct || !okProduced || !okExpires || user <= 0 || produced.After(today) || !expires.After(produced) || expires.Before(today) ||
		!(in.Quantity > 0) || in.Quantity > maxQuantity || math.Abs(in.Quantity*1000-math.Round(in.Quantity*1000)) > 1e-6 ||
		utf8.RuneCountInString(in.ShelfLife) > maxShelfLife || utf8.RuneCountInString(in.Comment) > maxComment {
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

// Finish is set by the store on a pending or approved position; another status is a conflict.
func (s *Service) Finish(ctx context.Context, id, user int64) error {
	if id <= 0 || user <= 0 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.FinishMarkdown(ctx, id, user, s.timezone))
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
