package postgres

import (
	"context"
	"testing"

	"rms/internal/domain/models"
)

// The stores closed in 1C («ЯЯЯ…») are left out of the sales plans and the equipment.
func TestClosedStoresLeftOut(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const open, closed = "00000000-0000-0000-0000-0000000000a1", "00000000-0000-0000-0000-0000000000a2"
	if _, err := s.db.Exec(`INSERT INTO stores(id,code,name,address) VALUES($1,'10001','01_Открытая',''),($2,'8061','ЯЯЯ_8061_Куусинена','')`, open, closed); err != nil {
		t.Fatal(err)
	}
	var admin int64
	if err := s.db.QueryRow("INSERT INTO users(name,user_token,password) VALUES('Проверка','closed','x') RETURNING id").Scan(&admin); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportSalesPlan(ctx, models.SalesPlanImport{Year: 2027, Month: 5, File: "план.xlsx", Rows: []models.SalesPlanRow{{StoreID: open, Amount: 3_100_000}, {StoreID: closed, Amount: 900_000}}}, admin, "UTC"); err != nil {
		t.Fatal(err)
	}
	year, err := s.SalesPlanYear(ctx, 2027, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range year.Stores {
		if v.ID == closed {
			t.Fatal("closed store listed")
		}
	}
	for _, v := range year.Plans {
		if v.StoreID == closed {
			t.Fatal("plan of a closed store")
		}
	}
	days, err := s.SalesPlanDays(ctx, 2027, 5, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if len(days.Stores) != 1 || days.Stores[0].StoreID != open {
		t.Fatalf("days: %+v", days.Stores)
	}
	stores, err := s.EquipmentStores(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range stores {
		if v.ID == closed {
			t.Fatal("closed store in the equipment")
		}
	}
}
