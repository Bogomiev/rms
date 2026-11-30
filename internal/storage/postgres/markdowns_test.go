package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

func TestMarkdowns(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const tz = "UTC"
	const store, other = "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002"
	const piece, weighed = "00000000-0000-0000-0000-0000000000a1", "00000000-0000-0000-0000-0000000000a2"
	const priceType = "00000000-0000-0000-0000-0000000000f1"
	for _, f := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO stores(id,code,name,address,price_type) VALUES($1,'001','Первая','',$3),($2,'002','Вторая','',$3)`, []any{store, other, priceType}},
		{`INSERT INTO products(id,code,name,parent_id,marking_type,is_weight) VALUES($1,'ЦБ-1','Форель х/к','00000000-0000-0000-0000-000000000000','',false),($2,'ЦБ-2','Горбуша весовая','00000000-0000-0000-0000-000000000000','',true)`, []any{piece, weighed}},
		{`INSERT INTO product_barcodes(product_id,position,barcode,unit,ratio,is_base) VALUES($1,0,'4607001000011','шт',1,true),($2,0,'2_1023400000_','кг',1,true)`, []any{piece, weighed}},
		{`INSERT INTO prices(period,price_type,product_id,price) VALUES('2020-01-01',$1,$2,549),('2020-01-01',$1,$3,1290)`, []any{priceType, piece, weighed}},
	} {
		if _, err := s.db.Exec(f.q, f.args...); err != nil {
			t.Fatal(err)
		}
	}
	var seller int64
	if err := s.db.QueryRowContext(ctx, "INSERT INTO users(name,user_token,password) VALUES('Соколов','seller','x') RETURNING id").Scan(&seller); err != nil {
		t.Fatal(err)
	}

	// A piece product is found by its barcode, a weighed one by the PLU template, with the store price.
	p, found, err := s.MarkdownProduct(ctx, store, []string{"4607001000011"}, tz)
	if err != nil || p.ID != piece || found != "4607001000011" || *p.Price != "549.00" || p.IsWeight {
		t.Fatalf("piece: %+v %q %v", p, found, err)
	}
	p, found, err = s.MarkdownProduct(ctx, store, []string{"2210234012344", "2_1023400000_", "10234"}, tz)
	if err != nil || p.ID != weighed || found != "2_1023400000_" || !p.IsWeight {
		t.Fatalf("weighed: %+v %q %v", p, found, err)
	}
	if _, _, err = s.MarkdownProduct(ctx, store, []string{"000"}, tz); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown barcode: %v", err)
	}

	today := time.Now().UTC()
	day := func(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") }
	batch := models.MarkdownInput{StoreID: store, ProductID: piece, Quantity: 6, Produced: day(-12), Expires: day(3), ShelfLife: "15 сут", Comment: "Помята упаковка"}
	first, err := s.AddMarkdown(ctx, batch, seller, tz)
	if err != nil {
		t.Fatal(err)
	}
	// The same active batch is a conflict; another production date is another batch.
	if _, err = s.AddMarkdown(ctx, batch, seller, tz); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("duplicate batch: %v", err)
	}
	second, err := s.AddMarkdown(ctx, models.MarkdownInput{StoreID: store, ProductID: weighed, Quantity: 1.245, Produced: day(-8), Expires: day(2)}, seller, tz)
	if err != nil {
		t.Fatal(err)
	}
	third, err := s.AddMarkdown(ctx, models.MarkdownInput{StoreID: other, ProductID: piece, Quantity: 2, Produced: day(-10), Expires: day(1)}, seller, tz)
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.Markdown(ctx, first, tz)
	if err != nil || m.Status != "pending" || m.Quantity != 6 || m.Barcode != "4607001000011" || *m.Price != "549.00" || m.CreatedBy != "Соколов" || m.StoreCode != "001" ||
		m.Produced != day(-12) || m.ShelfLife != "15 сут" || m.Comment != "Помята упаковка" || len(m.Photos) != 0 || m.Discount != nil {
		t.Fatalf("position: %+v %v", m, err)
	}

	// Photos are added while the position is pending.
	if err = s.AddMarkdownPhoto(ctx, models.MarkdownPhoto{ID: "00000000-0000-0000-0000-0000000000b1", MarkdownID: first, Key: "markdowns/1/a", ContentType: "image/jpeg", Size: 10}, seller, tz); err != nil {
		t.Fatal(err)
	}
	photo, err := s.MarkdownPhoto(ctx, "00000000-0000-0000-0000-0000000000b1")
	if err != nil || photo.Key != "markdowns/1/a" || photo.MarkdownID != first {
		t.Fatalf("photo: %+v %v", photo, err)
	}

	// Positions pending for 20 minutes are approved automatically with the discount, by nobody.
	if n, err := s.ApproveDueMarkdowns(ctx, 20*time.Minute, 30, tz); err != nil || n != 0 {
		t.Fatalf("nothing is due yet: %d %v", n, err)
	}
	if _, err = s.db.Exec("UPDATE markdowns SET created_at=created_at - interval '21 minutes',status_at=status_at - interval '21 minutes' WHERE id IN ($1,$2,$3)", first, second, third); err != nil {
		t.Fatal(err)
	}
	// The store may finish a pending position too: it is not approved then.
	if err = s.FinishMarkdown(ctx, second, seller, tz); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ApproveDueMarkdowns(ctx, 20*time.Minute, 30, tz); err != nil || n != 2 {
		t.Fatalf("due: %d %v", n, err)
	}
	if n, _ := s.ApproveDueMarkdowns(ctx, 20*time.Minute, 30, tz); n != 0 {
		t.Fatalf("approved twice: %d", n)
	}
	m, _ = s.Markdown(ctx, first, tz)
	if m.Status != "approved" || m.Discount == nil || *m.Discount != 30 || m.StatusBy != "" {
		t.Fatalf("approved: %+v", m)
	}
	if m, _ = s.Markdown(ctx, second, tz); m.Status != "done" || m.Discount != nil {
		t.Fatalf("finished before approval: %+v", m)
	}
	if err = s.AddMarkdownPhoto(ctx, models.MarkdownPhoto{ID: "00000000-0000-0000-0000-0000000000b2", MarkdownID: first, Key: "markdowns/1/b", ContentType: "image/jpeg", Size: 10}, seller, tz); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("photo after the approval: %v", err)
	}
	// The database keeps the approval consistent: it needs a discount, a pending position has none.
	if _, err = s.db.Exec("UPDATE markdowns SET discount=NULL WHERE id=$1", first); err == nil {
		t.Fatal("approval without a discount saved")
	}
	// A finished batch may be sent again.
	again, err := s.AddMarkdown(ctx, models.MarkdownInput{StoreID: store, ProductID: weighed, Quantity: 1, Produced: day(-8), Expires: day(2)}, seller, tz)
	if err != nil {
		t.Fatalf("finished batch sent again: %v", err)
	}

	// The store finishes approved positions; finished ones keep the discount.
	if err = s.FinishMarkdown(ctx, first, seller, tz); err != nil {
		t.Fatal(err)
	}
	if err = s.FinishMarkdown(ctx, second, seller, tz); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("finished twice: %v", err)
	}
	if err = s.FinishMarkdown(ctx, 999999, seller, tz); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown position: %v", err)
	}
	m, _ = s.Markdown(ctx, first, tz)
	if m.Status != "done" || *m.Discount != 30 || m.StatusBy != "Соколов" || len(m.Photos) != 1 {
		t.Fatalf("finished: %+v", m)
	}
	var history, automatic int
	if err = s.db.QueryRow("SELECT count(*),count(*) FILTER (WHERE user_id IS NULL AND status='approved') FROM markdown_history WHERE markdown_id=$1", first).Scan(&history, &automatic); err != nil || history != 3 || automatic != 1 {
		t.Fatalf("history: %d %d %v", history, automatic, err)
	}

	// The store sees active positions and those finished today; older ones drop out.
	list, err := s.Markdowns(ctx, store, tz)
	if err != nil || len(list) != 3 {
		t.Fatalf("store list: %+v %v", list, err)
	}
	if _, err = s.db.Exec("UPDATE markdowns SET status_at=status_at - interval '2 days' WHERE id=$1", first); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.Markdowns(ctx, store, tz); len(list) != 2 || list[1].ID != again {
		t.Fatalf("yesterday's finished position listed: %+v", list)
	}
	if list, _ = s.Markdowns(ctx, other, tz); len(list) != 1 || list[0].ID != third || list[0].Status != "approved" {
		t.Fatalf("other store: %+v", list)
	}
}
