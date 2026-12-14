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
	pending   error
	due       []any
	withdrawn int64
	listed    []string
	sent      models.ReturnRequest
	message   models.Message
	document  string
	markdowns map[int64]models.Markdown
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
	if v, ok := s.markdowns[id]; ok {
		return v, nil
	}
	return models.Markdown{ID: id}, nil
}
func (s *stub) ApproveDueMarkdowns(_ context.Context, after time.Duration, discount int, tz string) (int64, error) {
	s.due = []any{after, discount, tz}
	return 2, nil
}
func (s *stub) MarkdownPending(context.Context, int64) error { return s.pending }
func (s *stub) WithdrawMarkdown(_ context.Context, id int64, _ int64, _ string) error {
	s.withdrawn = id
	return nil
}
func (s *stub) AddMarkdownPhoto(_ context.Context, p models.MarkdownPhoto, _ int64, _ string) error {
	s.photo = p
	return nil
}
func (s *stub) Markdowns(_ context.Context, store, kind string, _ string) ([]models.Markdown, error) {
	s.listed = []string{store, kind}
	return nil, nil
}
func (s *stub) SendMarkdownReturns(_ context.Context, store string, ids []int64, r models.ReturnRequest, m models.Message, _ int64, _ string) error {
	s.sent, s.message = r, m
	return nil
}
func (s *stub) WriteOffMarkdowns(_ context.Context, store string, ids []int64, document string, _ int64, _ string) error {
	s.document = document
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
	if st.added.StoreID != strings.ToLower(store) || st.added.Comment != "Подтаял" || st.added.Marks != nil {
		t.Fatalf("normalized: %+v", st.added)
	}

	// The marking codes: one per unit, of the form of a code, not repeated; trimmed.
	const a, b = "(01)04607012345678(21)abc(93)dGVz", "(01)04607012345678(21)xyz(93)dGVz"
	for i, in := range []models.MarkdownInput{
		with(func(v *models.MarkdownInput) { v.Quantity, v.Marks = 2, []string{a} }),
		with(func(v *models.MarkdownInput) { v.Quantity, v.Marks = 2, []string{a, a} }),
		with(func(v *models.MarkdownInput) { v.Quantity, v.Marks = 1, []string{"4607012345678"} }),
		with(func(v *models.MarkdownInput) { v.Quantity, v.Marks = 1, []string{" "} }),
		with(func(v *models.MarkdownInput) { v.Quantity, v.Marks = 1.5, []string{a} }),
	} {
		if _, err := s.Add(ctx, in, 1); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("marks %d: %v", i, err)
		}
	}
	if _, err := s.Add(ctx, with(func(v *models.MarkdownInput) { v.Quantity, v.Marks = 2, []string{" " + a, b} }), 1); err != nil {
		t.Fatal(err)
	}
	if len(st.added.Marks) != 2 || st.added.Marks[0] != a {
		t.Fatalf("marks: %v", st.added.Marks)
	}

	// A return or a write-off of an expired batch may be sent, a markdown may not; the kind is one of the three.
	expired := func(kind string) models.MarkdownInput {
		return with(func(v *models.MarkdownInput) { v.Kind, v.Produced, v.Expires = kind, day(-10), day(-1) })
	}
	for _, kind := range []string{"return", "writeoff"} {
		if _, err := s.Add(ctx, expired(kind), 1); err != nil || st.added.Kind != kind {
			t.Fatal(kind, err, st.added.Kind)
		}
	}
	if _, err := s.Add(ctx, expired("other"), 1); !errors.Is(err, services.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := s.Add(ctx, base, 1); err != nil || st.added.Kind != "markdown" {
		t.Fatal(err, st.added.Kind)
	}
	if _, err := s.StoreMarkdowns(ctx, store, ""); err != nil || st.listed[1] != "markdown" {
		t.Fatal(err, st.listed)
	}
	if _, err := s.StoreMarkdowns(ctx, store, "x"); !errors.Is(err, services.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestSend(t *testing.T) {
	const caviar, milk = "00000000-0000-0000-0000-0000000000c1", "00000000-0000-0000-0000-0000000000c2"
	const seller = "00000000-0000-0000-0000-0000000000d1"
	id := strings.ToLower(store)
	st := &stub{markdowns: map[int64]models.Markdown{
		1: {ID: 1, StoreID: id, Kind: "return", Status: "approved", ProductID: caviar, Quantity: 1, Marks: []string{"m1"}},
		2: {ID: 2, StoreID: id, Kind: "return", Status: "approved", ProductID: milk, Quantity: 0.5},
		3: {ID: 3, StoreID: id, Kind: "return", Status: "approved", ProductID: caviar, Quantity: 2, Marks: []string{"m2", "m3"}},
		4: {ID: 4, StoreID: id, Kind: "return", Status: "pending", ProductID: milk, Quantity: 1},
		5: {ID: 5, StoreID: id, Kind: "writeoff", Status: "approved", ProductID: milk, Quantity: 1},
	}}
	s := New(st, nil, "UTC")
	ctx := context.Background()
	in := models.GoodsSend{StoreID: store, Kind: "return", IDs: []int64{1, 2, 3}, Seller: seller}
	for i, bad := range []models.GoodsSend{
		{StoreID: store, Kind: "return", IDs: []int64{1, 1}, Seller: seller},
		{StoreID: store, Kind: "return", Seller: seller},
		{StoreID: store, Kind: "return", IDs: []int64{1}},
		{StoreID: store, Kind: "markdown", IDs: []int64{1}, Seller: seller},
		{StoreID: "x", Kind: "return", IDs: []int64{1}, Seller: seller},
		{StoreID: store, Kind: "writeoff", IDs: []int64{5}, Document: strings.Repeat("я", 101)},
	} {
		if err := s.Send(ctx, bad, 1); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%d: %v", i, err)
		}
	}
	for _, ids := range [][]int64{{1, 4}, {5}} {
		if err := s.Send(ctx, models.GoodsSend{StoreID: store, Kind: "return", IDs: ids, Seller: seller}, 1); !errors.Is(err, services.ErrConflict) {
			t.Fatal(ids, err)
		}
	}
	// The lines of a product are joined: the caviar of two batches is one line of 3 with its 3 marks.
	if err := s.Send(ctx, in, 9); err != nil {
		t.Fatal(err)
	}
	r := st.sent
	if r.Manager != 9 || r.Seller.String() != seller || r.Status != models.ReturnNew || len(r.Items) != 2 ||
		r.Items[0].ProductID.String() != caviar || r.Items[0].Amount != 3 || len(r.Items[0].Marks) != 3 || r.Items[0].Line != 1 ||
		r.Items[1].Amount != 0.5 || r.Items[1].Line != 2 || st.message.Handler != "return_request" || !strings.Contains(string(st.message.Payload), r.ID.String()) {
		t.Fatalf("sent: %+v %s", r, st.message.Payload)
	}
	if err := s.Send(ctx, models.GoodsSend{StoreID: store, Kind: "writeoff", IDs: []int64{5}, Document: " АКТ-17 "}, 1); err != nil || st.document != "АКТ-17" {
		t.Fatal(err, st.document)
	}
}

func TestWithdraw(t *testing.T) {
	st := &stub{}
	s := New(st, nil, "UTC")
	if err := s.Withdraw(context.Background(), 0, 1); !errors.Is(err, services.ErrInvalid) {
		t.Fatal(err)
	}
	if err := s.Withdraw(context.Background(), 7, 1); err != nil || st.withdrawn != 7 {
		t.Fatal(err, st.withdrawn)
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
