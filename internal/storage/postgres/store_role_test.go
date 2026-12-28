package postgres

import (
	"context"
	"slices"
	"testing"

	"rms/internal/domain/models"
)

// Migration 039: the roles of the store side become «Магазин» (store) on every position that had any of them, with
// their applications; the manager role becomes marketing (the same role, its positions and applications stay); the
// positions get titles. Replayed over the roles as they were before.
func TestStoreRoleMigration(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	for _, q := range []string{
		// The roles of migrations 058 and 061 have applications 039 does not know yet.
		`DELETE FROM position_roles WHERE role_id IN (SELECT id FROM roles WHERE name IN ('supplies-picker','technician'))`,
		`DELETE FROM positions WHERE name IN ('supplies-picker','technician')`,
		`DELETE FROM roles WHERE name IN ('supplies-picker','technician')`,
		`DELETE FROM position_roles WHERE role_id=(SELECT id FROM roles WHERE name='store')`,
		`DELETE FROM roles WHERE name='store'`,
		`ALTER TABLE positions DROP COLUMN title`,
		`INSERT INTO roles(name,title) VALUES('orders','Интернет-заказы'),('products','Товары'),('documents','Документы'),
 ('goods-receipts','Приёмка товара'),('goods-distribution','Распределение товара'),('cash-collection','Инкассация')`,
		`INSERT INTO positions(name) VALUES('kassa')`,
		`INSERT INTO position_roles(position_id,role_id) SELECT p.id,r.id FROM positions p JOIN roles r ON
 (p.name='seller' AND r.name IN ('orders','products','documents','goods-receipts','goods-distribution'))
 OR (p.name='kassa' AND r.name IN ('orders','cash-collection'))`,
		`INSERT INTO role_apps(role_id,app) SELECT id,'equipment' FROM roles WHERE name='goods-distribution'`,
		`DELETE FROM schema_migrations WHERE version='039_store_role.sql'`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	// The manager role as it was (migrations 014, 035): the position manager with it, «Стопперы».
	var manager int64
	if err := s.db.QueryRow(`UPDATE roles SET name='manager',title='Менеджер' WHERE name='marketing' RETURNING id`).Scan(&manager); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, s.db); err != nil {
		t.Fatal(err)
	}

	roles, err := s.Roles(ctx, models.UserPage{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]models.Role{}
	for _, r := range roles {
		byName[r.Name] = r
	}
	for _, old := range []string{"orders", "products", "documents", "goods-receipts", "goods-distribution", "manager"} {
		if _, ok := byName[old]; ok {
			t.Fatalf("role %s left", old)
		}
	}
	store, marketing := byName["store"], byName["marketing"]
	if store.Title != "Магазин" || !slices.Equal(store.Apps, []string{"equipment", "store"}) {
		t.Fatalf("store: %+v", store)
	}
	if marketing.ID != manager || marketing.Title != "Маркетинг" || !slices.Equal(marketing.Apps, []string{"stoppers"}) {
		t.Fatalf("marketing: %+v", marketing)
	}
	if _, ok := byName["cash-collection"]; !ok {
		t.Fatal("cash-collection merged")
	}

	positions, err := s.Positions(ctx, models.UserPage{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range positions {
		names := []string{}
		for _, r := range p.Roles {
			names = append(names, r.Name)
		}
		want, title := map[string][]string{"admin": {"admin"}, "seller": {"store"}, "kassa": {"cash-collection", "store"}, "manager": {"marketing"}}[p.Name],
			map[string]string{"admin": "Администратор", "seller": "Продавец", "kassa": "", "manager": "Маркетинг"}[p.Name]
		slices.Sort(names)
		if !slices.Equal(names, want) || p.Title != title {
			t.Fatalf("position %s: roles %v title %q", p.Name, names, p.Title)
		}
	}

	// The users see the title of the position; the code stays (the admin position is found by it).
	var shown string
	if err = s.db.QueryRow(`INSERT INTO users(name,user_token,password,position) VALUES('Продавец','seller-title','x',(SELECT id FROM positions WHERE name='seller')) RETURNING id`).Scan(new(int64)); err != nil {
		t.Fatal(err)
	}
	u, err := s.User(ctx, "seller-title")
	if err != nil {
		t.Fatal(err)
	}
	if u.PositionName != nil {
		shown = *u.PositionName
	}
	if shown != "Продавец" {
		t.Fatalf("position name: %q", shown)
	}
}
