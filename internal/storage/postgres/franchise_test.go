package postgres

import (
	"context"
	"testing"

	"rms/internal/domain/models"
)

// «АРМ УФ»: the user is given an owner (franchise) in the administration; the stores of the owner are its stores. The
// monitoring tells the owner of every store.
func TestFranchiseOwner(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const store, other = "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002"
	var owner int64
	if err := s.db.QueryRowContext(ctx, "INSERT INTO store_owners(name,franchise) VALUES('ИП Петров',true) RETURNING id").Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO stores(id,code,name,address,owner_id) VALUES($1,'001','Первая','',$3),($2,'002','Вторая','',NULL)`, store, other, owner); err != nil {
		t.Fatal(err)
	}
	id, err := s.AddUserWithPosition(ctx, models.UserInput{Name: "Петров", UserToken: "petrov", Password: "x", OwnerID: &owner})
	if err != nil {
		t.Fatal(err)
	}
	// The franchises: a user without an owner sees and chooses them; an own owner is not among them.
	if _, err = s.db.ExecContext(ctx, "INSERT INTO store_owners(name,franchise) VALUES('Своя сеть',false)"); err != nil {
		t.Fatal(err)
	}
	if list, err := s.FranchiseOwners(ctx); err != nil || len(list) != 1 || list[0].ID != owner || list[0].Name != "ИП Петров" {
		t.Fatal(list, err)
	}
	if got, name, err := s.UserOwner(ctx, id); err != nil || got != owner || name != "ИП Петров" {
		t.Fatal(got, name, err)
	}
	if v, err := s.UserByID(ctx, id); err != nil || v.OwnerID == nil || *v.OwnerID != owner {
		t.Fatalf("user: %+v %v", v, err)
	}
	if got, _ := s.StoreOwner(ctx, store); got != owner {
		t.Fatal("store owner", got)
	}
	if got, err := s.StoreOwner(ctx, other); err != nil || got != 0 {
		t.Fatal("no owner", got, err)
	}
	monitor, err := s.StoreMonitor(ctx, "UTC", "today")
	if err != nil {
		t.Fatal(err)
	}
	owners := map[string]int64{}
	for _, v := range monitor.Stores {
		owners[v.StoreID] = v.OwnerID
	}
	if owners[store] != owner || owners[other] != 0 {
		t.Fatalf("monitor owners: %v", owners)
	}
	// Saved without an owner, the user manages none.
	if err = s.SaveUser(ctx, id, models.UserInput{Name: "Петров", UserToken: "petrov"}); err != nil {
		t.Fatal(err)
	}
	if got, name, _ := s.UserOwner(ctx, id); got != 0 || name != "" {
		t.Fatal("cleared", got, name)
	}
}
