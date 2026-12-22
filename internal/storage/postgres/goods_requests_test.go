package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

// The requests of «АРМ товароведа»: markdowns, returns and write-offs in one list; the office approves or rejects a
// pending one with a message; only markdowns are approved automatically and only they are in the list of the store; a
// markdown approved automatically is marked checked once.
func TestGoodsRequests(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const tz = "UTC"
	const store, product = "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-0000000000a1"
	for _, q := range []string{
		`INSERT INTO stores(id,code,name,address) VALUES('` + store + `','001','Первая','')`,
		`INSERT INTO products(id,code,name,parent_id,marking_type,is_weight) VALUES('` + product + `','ЦБ-1','Форель х/к','00000000-0000-0000-0000-000000000000','',false)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	var seller, office int64
	if err := s.db.QueryRowContext(ctx, "INSERT INTO users(name,user_token,password) VALUES('Соколов','seller','x') RETURNING id").Scan(&seller); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRowContext(ctx, "INSERT INTO users(name,user_token,password) VALUES('Ковалёва','office','x') RETURNING id").Scan(&office); err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC()
	day := func(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") }
	markdown, err := s.AddMarkdown(ctx, models.MarkdownInput{StoreID: store, ProductID: product, Quantity: 2, Produced: day(-10), Expires: day(3)}, seller, tz)
	if err != nil {
		t.Fatal(err)
	}
	// A return and a write-off of the same batch (the store side sends them later; here — straight into the table).
	add := func(kind, reason string) int64 {
		var id int64
		if err := s.db.QueryRowContext(ctx, `INSERT INTO markdowns(store_id,product_id,quantity,produced,expires,kind,reason,created_by,created_at,status_by,status_at)
 VALUES($1,$2,1,$3,$4,$5,$6,$7,now() AT TIME ZONE 'UTC',$7,now() AT TIME ZONE 'UTC') RETURNING id`, store, product, day(-10), day(3), kind, reason, seller).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	ret, writeoff := add(models.RequestReturn, "Брак поставщика"), add(models.RequestWriteOff, "Бой / повреждение")
	list, err := s.GoodsRequests(ctx, 30, tz)
	if err != nil || len(list) != 3 {
		t.Fatalf("requests: %+v %v", list, err)
	}
	kinds := map[int64]string{}
	for _, v := range list {
		kinds[v.ID] = v.Kind
	}
	if kinds[markdown] != "markdown" || kinds[ret] != "return" || kinds[writeoff] != "writeoff" {
		t.Fatalf("kinds: %v", kinds)
	}
	// The store sees its markdowns only.
	own, err := s.Markdowns(ctx, store, "markdown", tz)
	if err != nil || len(own) != 1 || own[0].ID != markdown {
		t.Fatalf("store list: %+v %v", own, err)
	}

	// The auto approval takes the markdowns only.
	if _, err = s.db.Exec(`UPDATE markdowns SET status_at=status_at - interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ApproveDueMarkdowns(ctx, 20*time.Minute, 30, tz); err != nil || n != 1 {
		t.Fatalf("auto approval: %d %v", n, err)
	}
	v, err := s.Markdown(ctx, markdown, tz)
	if err != nil || v.Status != "approved" || v.StatusBy != "" || *v.Discount != 30 || v.CheckedAt != "" {
		t.Fatalf("auto approved: %+v %v", v, err)
	}
	// Approved automatically: checked once; a decision on it is a conflict.
	if err = s.CheckGoodsRequest(ctx, markdown, office, tz); err != nil {
		t.Fatal(err)
	}
	if err = s.CheckGoodsRequest(ctx, markdown, office, tz); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("checked twice: %v", err)
	}
	if err = s.CheckGoodsRequest(ctx, 999999, office, tz); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("check unknown: %v", err)
	}
	if v, _ = s.Markdown(ctx, markdown, tz); v.CheckedBy != "Ковалёва" || v.CheckedAt == "" {
		t.Fatalf("checked: %+v", v)
	}
	if err = s.DecideGoodsRequest(ctx, markdown, false, nil, "Нет", office, tz); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("decide approved: %v", err)
	}

	// The office approves the return and rejects the write-off with a message.
	if err = s.DecideGoodsRequest(ctx, ret, true, nil, "", office, tz); err != nil {
		t.Fatal(err)
	}
	if err = s.DecideGoodsRequest(ctx, writeoff, false, nil, "Нет фото брака", office, tz); err != nil {
		t.Fatal(err)
	}
	r, _ := s.Markdown(ctx, ret, tz)
	w, _ := s.Markdown(ctx, writeoff, tz)
	if r.Status != "approved" || r.StatusBy != "Ковалёва" || r.Discount != nil || w.Status != "rejected" || w.Decision != "Нет фото брака" {
		t.Fatalf("decided: %+v %+v", r, w)
	}
	// A discount on a return breaks the table rules.
	if _, err = s.db.Exec(`UPDATE markdowns SET discount=10 WHERE id=$1`, ret); err == nil {
		t.Fatal("a return took a discount")
	}
	// A rejected batch may be sent again (add fails the test on a conflict).
	add(models.RequestWriteOff, "Бой / повреждение")

	// The approval is cancelled — of the markdown approved automatically and of the return approved by the office: they
	// are pending again without the discount and the check, and RMS does not approve them automatically any more.
	for _, id := range []int64{markdown, ret} {
		if err = s.RevokeGoodsRequest(ctx, id, office, tz); err != nil {
			t.Fatal(err)
		}
	}
	if v, _ = s.Markdown(ctx, markdown, tz); v.Status != "pending" || v.Discount != nil || v.CheckedAt != "" || v.Decision != "" || !v.Manual || v.StatusBy != "Ковалёва" {
		t.Fatalf("revoked: %+v", v)
	}
	if err = s.RevokeGoodsRequest(ctx, markdown, office, tz); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("revoked twice: %v", err)
	}
	if err = s.RevokeGoodsRequest(ctx, writeoff, office, tz); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("revoke rejected: %v", err)
	}
	if _, err = s.db.Exec(`UPDATE markdowns SET status_at=status_at - interval '1 hour' WHERE id=$1`, markdown); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ApproveDueMarkdowns(ctx, 20*time.Minute, 30, tz); err != nil || n != 0 {
		t.Fatalf("auto approval of a revoked markdown: %d %v", n, err)
	}
	// The office decides it again.
	pct := 50
	if err = s.DecideGoodsRequest(ctx, markdown, true, &pct, "", office, tz); err != nil {
		t.Fatal(err)
	}
	if v, _ = s.Markdown(ctx, markdown, tz); v.Status != "approved" || *v.Discount != 50 {
		t.Fatalf("approved again: %+v", v)
	}
}

// The automatic approval of a pending markdown is stopped by the office; the settings of a user are kept; a request is
// found by its number and by the number of its document, however old, with the others of the document.
func TestGoodsRequestsHoldSearchSettings(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const tz = "UTC"
	const store, product = "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-0000000000a1"
	const linked, free = "00000000-0000-0000-0000-0000000000c1", "00000000-0000-0000-0000-0000000000c2"
	var user int64
	if err := s.db.QueryRowContext(ctx, "INSERT INTO users(name,user_token,password) VALUES('Ковалёва','office','x') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO stores(id,code,name,address) VALUES('` + store + `','001','Первая','')`,
		`INSERT INTO products(id,code,name,parent_id,marking_type,is_weight) VALUES('` + product + `','ЦБ-1','Форель х/к','00000000-0000-0000-0000-000000000000','',false)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{linked, free} {
		if _, err := s.db.Exec(`INSERT INTO return_request(id,store_id,date,status,number,manager,seller) VALUES($1,$2,now()-interval '200 days','COMPLETED',$3,$4,$1::uuid)`,
			id, store, map[string]string{linked: "ВП-000918", free: "ВП-000777"}[id], user); err != nil {
			t.Fatal(err)
		}
	}
	add := func(kind, status, document string, ret any) int64 {
		var id int64
		if err := s.db.QueryRowContext(ctx, `INSERT INTO markdowns(store_id,product_id,quantity,produced,expires,kind,status,document,return_request_id,created_by,created_at,status_by,status_at)
 VALUES($1,$2,1,current_date-floor(random()*100000)::int-10,current_date+3,$3,$4,$5,$6::uuid,$7,(now() AT TIME ZONE 'UTC')-interval '200 days',$7,(now() AT TIME ZONE 'UTC')-interval '200 days') RETURNING id`,
			store, product, kind, status, document, ret, user).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	markdown := add("markdown", "pending", "", nil)
	first, second := add("return", "done", "", linked), add("return", "done", "", linked)
	act, act2, other := add("writeoff", "done", "АС-7001", nil), add("writeoff", "done", "АС-7001", nil), add("writeoff", "done", "АС-9002", nil)

	if err := s.HoldGoodsRequest(ctx, markdown, user, tz); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{markdown, first} {
		if err := s.HoldGoodsRequest(ctx, id, user, tz); !errors.Is(err, storage.ErrConflict) {
			t.Fatalf("hold %d: %v", id, err)
		}
	}
	if err := s.HoldGoodsRequest(ctx, 999999, user, tz); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("hold unknown: %v", err)
	}
	if n, err := s.ApproveDueMarkdowns(ctx, 20*time.Minute, 30, tz); err != nil || n != 0 {
		t.Fatalf("a held markdown is approved: %d %v", n, err)
	}
	if h, err := s.GoodsRequestHistory(ctx, markdown); err != nil || len(h) != 1 || h[0].Status != "held" || h[0].By != "Ковалёва" {
		t.Fatalf("history: %+v %v", h, err)
	}
	if v, _ := s.Markdown(ctx, markdown, tz); v.Status != "pending" || !v.Manual || v.StatusAt != v.CreatedAt {
		t.Fatalf("held: %+v", v)
	}

	if list, _ := s.GoodsRequests(ctx, 90, tz); len(list) != 1 {
		t.Fatalf("the list holds the old ones: %d", len(list))
	}
	for _, c := range []struct {
		id       int64
		document string
		want     []int64
	}{{0, "вп000918", []int64{first, second}}, {first, "", []int64{first, second}}, {0, "ас7001", []int64{act, act2}}, {other, "", []int64{other}}, {0, "нет", nil}} {
		list, err := s.SearchGoodsRequests(ctx, c.id, c.document, 100, tz)
		if err != nil {
			t.Fatal(err)
		}
		got := map[int64]bool{}
		for _, v := range list {
			got[v.ID] = true
		}
		if len(got) != len(c.want) {
			t.Fatalf("%d %q: %v, want %v", c.id, c.document, got, c.want)
		}
		for _, id := range c.want {
			if !got[id] {
				t.Fatalf("%d %q: %v, want %v", c.id, c.document, got, c.want)
			}
		}
	}
	// A return linked to the requests is found among them, one made without a request — apart.
	if list, err := s.SearchStoreReturns(ctx, "вп000", 100, tz); err != nil || len(list) != 1 || list[0].ID != free {
		t.Fatalf("returns: %+v %v", list, err)
	}

	if v, err := s.GoodsRequestSettings(ctx, user); err != nil || v != nil {
		t.Fatalf("settings before: %+v %v", v, err)
	}
	if err := s.SetGoodsRequestSettings(ctx, user, models.RequestSettings{Scope: "fav", Favorites: []string{store}, ShowDone: true, Depth: 14}); err != nil {
		t.Fatal(err)
	}
	if v, err := s.GoodsRequestSettings(ctx, user); err != nil || v == nil || v.Scope != "fav" || !v.ShowDone || v.Depth != 14 || len(v.Favorites) != 1 {
		t.Fatalf("settings: %+v %v", v, err)
	}
}
