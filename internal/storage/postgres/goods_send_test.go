package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/storage"
)

// The store sends its approved returns to 1C as a return request with the message of the queue and writes off its
// approved write-offs with the document; the sent ones stay in its list with the number of the document of 1C.
func TestGoodsSend(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const tz = "UTC"
	const store, other, caviar, trout = "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002",
		"00000000-0000-0000-0000-0000000000a1", "00000000-0000-0000-0000-0000000000a2"
	for _, q := range []string{
		`INSERT INTO stores(id,code,name,address) VALUES('` + store + `','001','Первая',''),('` + other + `','002','Вторая','')`,
		`INSERT INTO products(id,code,name,parent_id,marking_type,is_weight) VALUES('` + caviar + `','ЦБ-1','Икра','00000000-0000-0000-0000-000000000000','Икра',false),
 ('` + trout + `','ЦБ-2','Форель','00000000-0000-0000-0000-000000000000','',true)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	var user int64
	if err := s.db.QueryRowContext(ctx, "INSERT INTO users(name,user_token,password) VALUES('Соколов','seller','x') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC()
	day := func(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") }
	add := func(in models.MarkdownInput) int64 {
		id, err := s.AddMarkdown(ctx, in, user, tz)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	mark := "(01)04607012345678(21)abc"
	ret := add(models.MarkdownInput{Kind: "return", StoreID: store, ProductID: caviar, Quantity: 1, Produced: day(-20), Expires: day(-2), Marks: []string{mark}})
	ret2 := add(models.MarkdownInput{Kind: "return", StoreID: store, ProductID: trout, Quantity: 0.75, Produced: day(-5), Expires: day(2)})
	pending := add(models.MarkdownInput{Kind: "return", StoreID: store, ProductID: trout, Quantity: 1, Produced: day(-6), Expires: day(2)})
	off := add(models.MarkdownInput{Kind: "writeoff", StoreID: store, ProductID: trout, Quantity: 2, Produced: day(-5), Expires: day(2)})
	foreign := add(models.MarkdownInput{Kind: "return", StoreID: other, ProductID: trout, Quantity: 1, Produced: day(-5), Expires: day(2)})
	for _, id := range []int64{ret, ret2, off, foreign} {
		if err := s.DecideGoodsRequest(ctx, id, true, nil, "", user, tz); err != nil {
			t.Fatal(err)
		}
	}
	if list, err := s.Markdowns(ctx, store, "return", tz); err != nil || len(list) != 3 {
		t.Fatalf("returns: %+v %v", list, err)
	}
	if list, _ := s.Markdowns(ctx, store, "markdown", tz); len(list) != 0 {
		t.Fatalf("markdowns: %+v", list)
	}

	request := func(items ...models.ReturnItem) models.ReturnRequest {
		return models.ReturnRequest{ID: uuid.New(), StoreID: uuid.MustParse(store), Seller: uuid.New(), Manager: user, Date: time.Now(), Status: models.ReturnNew, Items: items}
	}
	message := func(r models.ReturnRequest) models.Message {
		return models.Message{Handler: "return_request", Payload: []byte(`{"id":"` + r.ID.String() + `","store_id":"` + store + `"}`)}
	}
	// A pending return, a return of another store, a write-off: a conflict, nothing is sent.
	for _, ids := range [][]int64{{ret, pending}, {ret, foreign}, {ret, off}} {
		r := request(models.ReturnItem{Line: 1, ProductID: uuid.MustParse(caviar), Amount: 1, Marks: []string{mark}})
		if err := s.SendMarkdownReturns(ctx, store, ids, r, message(r), user, tz); !errors.Is(err, storage.ErrConflict) {
			t.Fatal(ids, err)
		}
	}
	r := request(models.ReturnItem{Line: 1, ProductID: uuid.MustParse(caviar), Amount: 1, Marks: []string{mark}},
		models.ReturnItem{Line: 2, ProductID: uuid.MustParse(trout), Amount: 0.75})
	if err := s.SendMarkdownReturns(ctx, store, []int64{ret, ret2}, r, message(r), user, tz); err != nil {
		t.Fatal(err)
	}
	var lines, queued int
	if err := s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM return_request_items WHERE return_request_id=$1),
 (SELECT count(*) FROM message_queue WHERE task_handler='return_request' AND payload->>'id'=$1::text)`, r.ID).Scan(&lines, &queued); err != nil || lines != 2 || queued != 1 {
		t.Fatal(lines, queued, err)
	}
	if err := s.SendMarkdownReturns(ctx, store, []int64{ret}, request(), message(r), user, tz); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("sent twice:", err)
	}
	v, err := s.Markdown(ctx, ret, tz)
	if err != nil || v.Status != "done" || v.ReturnRequestID != r.ID.String() || v.Document != "" || v.ReturnStatus != "NEW" || v.ReturnQueue != "pending" {
		t.Fatalf("sent: %+v %v", v, err)
	}
	// 1C gives the number: it is the document of the return; the office list of the returns does not repeat it.
	if _, err = s.db.Exec(`UPDATE return_request SET number='00077',status='PROCESSED' WHERE id=$1`, r.ID); err != nil {
		t.Fatal(err)
	}
	if v, _ = s.Markdown(ctx, ret2, tz); v.Document != "00077" || v.ReturnStatus != "PROCESSED" {
		t.Fatalf("number: %+v", v)
	}
	if list, _ := s.StoreReturns(ctx, 30, tz); len(list) != 0 {
		t.Fatalf("office returns: %+v", list)
	}
	// A return sent before the week stays while 1C gives no number.
	if _, err = s.db.Exec(`UPDATE markdowns SET status_at=status_at - interval '10 days' WHERE id IN ($1,$2)`, ret, ret2); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.Markdowns(ctx, store, "return", tz); len(list) != 1 || list[0].ID != pending {
		t.Fatalf("old sent: %+v", list)
	}
	if _, err = s.db.Exec(`UPDATE return_request SET number=NULL WHERE id=$1`, r.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.Markdowns(ctx, store, "return", tz); len(list) != 3 {
		t.Fatalf("waiting for 1C: %+v", list)
	}

	// The write-off: written off with the document, the document may be changed later; a return's may not.
	if err = s.WriteOffMarkdowns(ctx, store, []int64{off, pending}, "АКТ-1", user, tz); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if err = s.WriteOffMarkdowns(ctx, store, []int64{off}, "АКТ-1", user, tz); err != nil {
		t.Fatal(err)
	}
	if err = s.SetMarkdownDocument(ctx, off, "АКТ-2"); err != nil {
		t.Fatal(err)
	}
	if v, _ = s.Markdown(ctx, off, tz); v.Status != "done" || v.Document != "АКТ-2" || v.ReturnRequestID != "" || v.ReturnQueue != "" {
		t.Fatalf("written off: %+v", v)
	}
	if err = s.SetMarkdownDocument(ctx, ret, "x"); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if err = s.SetMarkdownDocument(ctx, 999999, "x"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatal(err)
	}
}
