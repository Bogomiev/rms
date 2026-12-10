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

// «АРМ ценообразователя»: the price types the open stores sell by are the models (named by the office, with a flagship
// store); a product has the regular price of a model since it changed, the one before, the next one and the
// promotional one with its end.
func TestPricing(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	a, pa, b, pc := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	s1, s2, s3, s4, s5, s6 := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	p1, p2 := uuid.New(), uuid.New()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO stores(id,code,name,address,status,price_type,price_type_promo) VALUES
 ($1,'1','01_Первый','ул. 1','on',$6,$7),($2,'2','02_Второй','','on',$6,$7),($3,'3','03_Сочи','','on',$8,'`+nilUUID+`'),
 ($4,'4','04_Архив','','arch',$6,$7),($5,'5','ЯЯЯ_5','','on',$8,'`+nilUUID+`'),($9,'6','06_Свой промо','','on',$6,$10)`, s1, s2, s3, s4, s5, a, pa, b, s6, pc)
	exec(`INSERT INTO products(id,parent_id,code,name,marking_type) VALUES ($1,$3,'00-1','Икра','БезОсобенностейУчета'),($2,$3,'00-2','Краб','БезОсобенностейУчета')`, p1, p2, uuid.Nil)
	exec(`INSERT INTO product_categories(code,category,grp,subgroup,file) VALUES ('00-1','Икра','Икра красная','Горбуша','t.xlsx')`)
	now := time.Now().UTC()
	at := func(days int) string { return now.Add(time.Duration(days)*24*time.Hour).Format(time.DateTime) }
	price := func(pt, product uuid.UUID, days int, v float64) {
		t.Helper()
		exec(`INSERT INTO prices(period,price_type,product_id,price,doc_id) VALUES ($1::timestamp,$2,$3,$4,$5)`, at(days), pt, product, v, uuid.New())
	}
	price(a, p1, -30, 100)
	price(a, p1, -20, 100)
	price(a, p1, -10, 120)
	price(a, p1, 5, 130)
	price(pa, p1, -2, 90)
	price(pa, p1, 3, 0)
	price(b, p1, -5, 200)
	price(a, p2, -1, 0)
	price(pc, p1, -1, 80)
	price(pc, p2, -1, 50)

	list, err := s.PriceModels(ctx)
	if err != nil || len(list) != 2 || list[0].PriceType != a.String() || list[0].Stores != 3 || list[0].PromoType != pa.String() ||
		list[1].PriceType != b.String() || list[1].Stores != 1 || list[1].PromoType != "" || list[0].Name != "" {
		t.Fatalf("models: %+v %v", list, err)
	}
	if err = s.SavePriceModel(ctx, a, "Москва", &s3); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("a flagship of another model: %v", err)
	}
	if err = s.SavePriceModel(ctx, uuid.New(), "Нет", nil); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("an unknown price type: %v", err)
	}
	if err = s.SavePriceModel(ctx, a, "Москва", &s1); err != nil {
		t.Fatal(err)
	}
	if err = s.SavePriceModel(ctx, b, "Сочи", nil); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.PriceModels(ctx); list[0].Name != "Москва" || list[0].Flagship != s1.String() || list[1].Name != "Сочи" || list[1].Flagship != "" {
		t.Fatalf("named: %+v", list)
	}

	stores, err := s.PricingStores(ctx)
	if err != nil || len(stores) != 6 || stores[0].Name != "01_Первый" || stores[0].PriceType != a.String() || stores[0].PromoType != pa.String() ||
		stores[2].PromoType != "" || !stores[4].Closed || stores[3].Status != "arch" {
		t.Fatalf("stores: %+v %v", stores, err)
	}

	products, err := s.PricedProducts(ctx, list, "UTC")
	if err != nil || len(products) != 1 || products[0].Code != "00-1" || products[0].Category != "Икра" || products[0].Subgroup != "Горбуша" {
		t.Fatalf("products: %+v %v", products, err)
	}
	day := func(days int) string { return now.Add(time.Duration(days) * 24 * time.Hour).Format(time.DateOnly) }
	pm, pb := products[0].Prices[a.String()], products[0].Prices[b.String()]
	if *pm.Price != 120 || *pm.Prev != 100 || pm.ChangedAt != day(-10) || *pm.Next != 130 || pm.NextAt != day(5) || *pm.Promo != 90 || pm.PromoEnd != day(3) {
		t.Fatalf("price of the model: %+v", pm)
	}
	// The promotional prices by the promotional price types of the open stores: the one of the model and the own one of
	// a store; a product without a regular price is left out.
	if len(products[0].Promos) != 2 || products[0].Promos[pa.String()] != (models.PromoPrice{Price: 90, End: day(3)}) ||
		products[0].Promos[pc.String()] != (models.PromoPrice{Price: 80}) {
		t.Fatalf("promotions of the stores: %+v", products[0].Promos)
	}
	if *pb.Price != 200 || pb.Prev != nil || pb.ChangedAt != day(-5) || pb.Next != nil || pb.Promo != nil {
		t.Fatalf("price without a promotion: %+v", pb)
	}

	history, err := s.PriceHistory(ctx, list, p1, 30)
	if err != nil || len(history) != 7 {
		t.Fatalf("history: %+v %v", history, err)
	}
	var regular, promo []float64
	for _, v := range history {
		if v.PriceType != a.String() {
			continue
		}
		if v.Promo {
			promo = append(promo, v.Price)
		} else {
			regular = append(regular, v.Price)
		}
	}
	if len(regular) != 4 || regular[0] != 130 || regular[3] != 100 || len(promo) != 2 || promo[0] != 0 {
		t.Fatalf("history of the model: %v %v", regular, promo)
	}
}
