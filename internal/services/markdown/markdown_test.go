package markdown

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type stub struct {
	Storage
	codes   []string
	product models.MarkdownProduct
	found   string
	added   models.MarkdownInput
	photo   models.MarkdownPhoto
	pending error
	due     []any
}

func (s *stub) MarkdownProduct(_ context.Context, _ string, codes []string, _ string) (models.MarkdownProduct, string, error) {
	s.codes = codes
	return s.product, s.found, nil
}
func (s *stub) AddMarkdown(_ context.Context, in models.MarkdownInput, _ int64, _ string) (int64, error) {
	s.added = in
	return 7, nil
}
func (s *stub) Markdown(_ context.Context, id int64, _ string) (models.Markdown, error) {
	return models.Markdown{ID: id}, nil
}
func (s *stub) ApproveDueMarkdowns(_ context.Context, after time.Duration, discount int, tz string) (int64, error) {
	s.due = []any{after, discount, tz}
	return 2, nil
}
func (s *stub) MarkdownPending(context.Context, int64) error { return s.pending }
func (s *stub) AddMarkdownPhoto(_ context.Context, p models.MarkdownPhoto, _ int64, _ string) error {
	s.photo = p
	return nil
}
func (s *stub) MarkdownPhoto(_ context.Context, id string) (models.MarkdownPhoto, error) {
	return models.MarkdownPhoto{ID: id, Key: s.photo.Key, ContentType: s.photo.ContentType}, nil
}

type objects struct{ saved map[string][]byte }

func (o *objects) Ensure(_ context.Context, key string, content []byte) error {
	o.saved[key] = content
	return nil
}
func (o *objects) Open(_ context.Context, key string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(o.saved[key])), nil
}

const store = "018E166F-4220-11F1-95F7-00155D1A2B22"

func TestBarcodes(t *testing.T) {
	codes, weight := services.BarcodeCandidates("2210234012344")
	if strings.Join(codes, ",") != "2210234012344,2_1023400000_,10234,10234" || weight != 1.234 {
		t.Fatalf("weighed: %v %v", codes, weight)
	}
	if codes, _ = services.BarcodeCandidates("2200012012345"); codes[3] != "12" {
		t.Fatalf("PLU without zeros: %v", codes)
	}
	// A wrong check digit or another length is an ordinary barcode.
	for _, code := range []string{"2210234012343", "4607001000011", "221023401234"} {
		if codes, weight = services.BarcodeCandidates(code); len(codes) != 1 || weight != 0 {
			t.Fatalf("%s: %v %v", code, codes, weight)
		}
	}
	st := &stub{product: models.MarkdownProduct{ID: "p", IsWeight: true}, found: "2_1023400000_"}
	s := New(st, nil, "UTC")
	ctx := context.Background()
	if p, err := s.Product(ctx, store, " 2210234012344 "); err != nil || p.Quantity != 1.234 {
		t.Fatalf("weighed scan: %+v %v", p, err)
	}
	st.found = "2210234012344"
	if p, _ := s.Product(ctx, store, "2210234012344"); p.Quantity != 0 {
		t.Fatalf("weighed product by its own barcode: %+v", p)
	}
	st.product.IsWeight, st.found = false, "4607001000011"
	if p, _ := s.Product(ctx, store, "4607001000011"); p.Quantity != 1 {
		t.Fatalf("piece: %+v", p)
	}
	if _, err := s.Product(ctx, "bad", "4607001000011"); !errors.Is(err, services.ErrInvalid) {
		t.Fatalf("bad store: %v", err)
	}
}

func TestAdd(t *testing.T) {
	st := &stub{}
	s := New(st, nil, "UTC")
	ctx := context.Background()
	today := time.Now().UTC()
	day := func(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") }
	base := models.MarkdownInput{StoreID: store, ProductID: "00000000-0000-0000-0000-0000000000a1", Quantity: 1.245, Produced: day(-5), Expires: day(3), Comment: " Подтаял "}
	with := func(change func(*models.MarkdownInput)) models.MarkdownInput { v := base; change(&v); return v }
	for i, in := range []models.MarkdownInput{
		with(func(v *models.MarkdownInput) { v.StoreID = "" }),
		with(func(v *models.MarkdownInput) { v.ProductID = "x" }),
		with(func(v *models.MarkdownInput) { v.Quantity = 0 }),
		with(func(v *models.MarkdownInput) { v.Quantity = 1.2345 }),
		with(func(v *models.MarkdownInput) { v.Produced = day(1) }),
		with(func(v *models.MarkdownInput) { v.Expires = day(-5) }),
		with(func(v *models.MarkdownInput) { v.Produced, v.Expires = day(-10), day(-1) }),
		with(func(v *models.MarkdownInput) { v.Produced = "05.11.2026" }),
		with(func(v *models.MarkdownInput) { v.Comment = strings.Repeat("я", 1001) }),
	} {
		if _, err := s.Add(ctx, in, 1); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%d: %v", i, err)
		}
	}
	// Today's expiry is still a markdown; the store id is normalized and the comment trimmed.
	if _, err := s.Add(ctx, with(func(v *models.MarkdownInput) { v.Expires = day(0) }), 1); err != nil {
		t.Fatal(err)
	}
	if st.added.StoreID != strings.ToLower(store) || st.added.Comment != "Подтаял" {
		t.Fatalf("normalized: %+v", st.added)
	}

}

func TestAutoApprove(t *testing.T) {
	st := &stub{}
	s := New(st, nil, "Europe/Moscow")
	ctx := context.Background()
	if n, err := s.ApproveDue(ctx); err != nil || n != 2 || st.due[0] != 20*time.Minute || st.due[1] != 30 || st.due[2] != "Europe/Moscow" {
		t.Fatalf("approve due: %d %v %v", n, err, st.due)
	}
}

func TestPhotos(t *testing.T) {
	st := &stub{}
	ctx := context.Background()
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 64)...)
	if _, err := New(st, nil, "UTC").AddPhoto(ctx, 1, jpeg, 1); !errors.Is(err, ErrPhotosUnavailable) {
		t.Fatalf("no storage: %v", err)
	}
	o := &objects{saved: map[string][]byte{}}
	s := New(st, o, "UTC")
	for i, content := range [][]byte{nil, []byte("<html>not an image</html>"), append(append([]byte{}, jpeg...), make([]byte, MaxPhotoBytes)...)} {
		if _, err := s.AddPhoto(ctx, 1, content, 1); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%d: %v", i, err)
		}
	}
	st.pending = services.ErrConflict
	if _, err := s.AddPhoto(ctx, 1, jpeg, 1); !errors.Is(err, services.ErrConflict) || len(o.saved) != 0 {
		t.Fatalf("approved position: %v %d", err, len(o.saved))
	}
	st.pending = nil
	id, err := s.AddPhoto(ctx, 5, jpeg, 1)
	if err != nil || st.photo.ID != id || st.photo.ContentType != "image/jpeg" || !strings.HasPrefix(st.photo.Key, "markdowns/5/"+id+"-") || len(o.saved) != 1 {
		t.Fatalf("photo: %+v %v", st.photo, err)
	}
	kind, body, err := s.Photo(ctx, id)
	if err != nil || kind != "image/jpeg" {
		t.Fatalf("read: %q %v", kind, err)
	}
	got, _ := io.ReadAll(body)
	if !bytes.Equal(got, jpeg) {
		t.Fatal("content changed")
	}
	if _, _, err = s.Photo(ctx, "bad"); !errors.Is(err, services.ErrInvalid) {
		t.Fatalf("bad id: %v", err)
	}
}
