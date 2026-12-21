package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

// The stores of «АРМ товароведа»: the archived and those closed in 1C left out; the managers are the users given the
// application and those assigned; a store is assigned and unassigned; the history of a request lists its changes.
func TestGoodsRequestStores(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const open, arch, closed, product = "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002", "00000000-0000-0000-0000-000000000003", "00000000-0000-0000-0000-0000000000a1"
	for _, q := range []string{
		`INSERT INTO stores(id,code,name,address) VALUES('` + open + `','001','Первая',''),('` + closed + `','003','ЯЯЯ_Третья','')`,
		`INSERT INTO stores(id,code,name,address,status) VALUES('` + arch + `','002','Вторая','','arch')`,
		`INSERT INTO products(id,code,name,parent_id,marking_type,is_weight) VALUES('` + product + `','ЦБ-1','Форель х/к','00000000-0000-0000-0000-000000000000','',false)`,
		`INSERT INTO roles(name,title) VALUES('goods','Товароведы')`,
		`INSERT INTO role_apps(role_id,app) SELECT id,'merchandiser' FROM roles WHERE name='goods'`,
		`INSERT INTO positions(name) VALUES('merch')`,
		`INSERT INTO position_roles(position_id,role_id) SELECT p.id,r.id FROM positions p,roles r WHERE p.name='merch' AND r.name='goods'`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	var merch, seller int64
	if err := s.db.QueryRowContext(ctx, "INSERT INTO users(name,user_token,password,position) SELECT 'Ковалёва','merch','x',id FROM positions WHERE name='merch' RETURNING id").Scan(&merch); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRowContext(ctx, "INSERT INTO users(name,user_token,password) VALUES('Соколов','seller','x') RETURNING id").Scan(&seller); err != nil {
		t.Fatal(err)
	}
	stores, managers, err := s.GoodsRequestStores(ctx)
	if err != nil || len(stores) != 1 || stores[0].ID != open || stores[0].Merchandiser != nil || len(managers) != 1 || managers[0].ID != merch {
		t.Fatalf("stores %+v managers %+v: %v", stores, managers, err)
	}
	if ok, err := s.UserHasApp(ctx, merch, models.AppMerchandiser); err != nil || !ok {
		t.Fatalf("has app: %v %v", ok, err)
	}
	if err = s.SetStoreMerchandiser(ctx, open, &merch); err != nil {
		t.Fatal(err)
	}
	// A user assigned keeps the list of the managers even without the application.
	if err = s.SetStoreMerchandiser(ctx, arch, &seller); err != nil {
		t.Fatal(err)
	}
	stores, managers, err = s.GoodsRequestStores(ctx)
	if err != nil || stores[0].Merchandiser == nil || *stores[0].Merchandiser != merch || len(managers) != 2 {
		t.Fatalf("assigned: %+v %+v %v", stores, managers, err)
	}
	if err = s.SetStoreMerchandiser(ctx, open, nil); err != nil {
		t.Fatal(err)
	}
	if stores, _, _ = s.GoodsRequestStores(ctx); stores[0].Merchandiser != nil {
		t.Fatalf("unassigned: %+v", stores)
	}
	if err = s.SetStoreMerchandiser(ctx, "00000000-0000-0000-0000-0000000000ff", nil); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown store: %v", err)
	}
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format("2006-01-02") }
	id, err := s.AddMarkdown(ctx, models.MarkdownInput{StoreID: open, ProductID: product, Quantity: 1, Produced: day(-5), Expires: day(2)}, seller, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	discount := 30
	if err = s.DecideGoodsRequest(ctx, id, true, &discount, "", merch, "UTC"); err != nil {
		t.Fatal(err)
	}
	events, err := s.GoodsRequestHistory(ctx, id)
	if err != nil || len(events) != 2 || events[0].Status != "pending" || events[0].By != "Соколов" || events[1].Status != "approved" || events[1].By != "Ковалёва" || events[1].At == "" {
		t.Fatalf("history: %+v %v", events, err)
	}
}
