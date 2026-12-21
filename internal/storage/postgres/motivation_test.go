package postgres

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

// «Мотивационные акции»: an action keeps its groups and products (named from the catalog), takes its uploaded files
// (a copied action copies the files of the other one) and drops the files it no longer refers to; a draft is
// removed, a published action stays; «Мой результат» sums the receipts of the seller by the products of the action.
func TestMotivationActions(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	var user int64
	if err := s.db.QueryRowContext(ctx, "INSERT INTO users(name,user_token,password) VALUES('Мельникова','admin','x') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	moscow := models.Store{ID: uuid.New(), Code: "1", Name: "01_Тверская", PriceType: uuid.New(), PriceTypePromo: uuid.New()}
	region := models.Store{ID: uuid.New(), Code: "2", Name: "02_Люберцы", PriceType: uuid.New(), PriceTypePromo: uuid.New()}
	for _, st := range []*models.Store{&moscow, &region} {
		if _, err := s.AddStore(ctx, st); err != nil {
			t.Fatal(err)
		}
	}
	caviar, fish := uuid.New(), uuid.New()
	if err := s.SaveGoods(ctx, models.Goods{Items: []models.Product{{ID: caviar, Code: "10112", Name: "Икра горбуши, 140 г"}, {ID: fish, Code: "30310", Name: "Форель с/с", IsWeight: true}}}); err != nil {
		t.Fatal(err)
	}
	picture, err := s.AddMotivationFile(ctx, models.MotivationFile{Name: "banner.png", Type: "image/png", Content: []byte("png")})
	if err != nil {
		t.Fatal(err)
	}
	a := models.MotivationAction{Name: "Икра к праздникам", From: "2026-12-01", To: "2026-12-31",
		Groups: []models.MotivationGroup{{ID: "g1", Name: "Москва", Stores: []string{moscow.ID.String()}}, {ID: "g2", Name: "Область", Stores: []string{region.ID.String()}}},
		Items:  []models.MotivationItem{{ProductID: caviar.String(), Unit: "pc", Pay: map[string]float64{"g1": 30, "g2": 40}}, {ProductID: fish.String(), Unit: "pct", Pay: map[string]float64{"g1": 3, "g2": 5}}},
		Widget: models.MotivationWidget{Image: &models.MotivationFileRef{ID: picture.ID}, From: "2026-11-28", To: "2026-12-31", Details: "list", Show: models.MotivationShow{Name: true, My: true}},
		Results: models.MotivationResults{From: "2027-01-01", To: "2027-01-07", Mode: "template", Template: "podium", Scope: "all",
			Data: map[string]models.MotivationResultData{"_": {File: "Итоги.xlsx", Rows: []models.MotivationResultRow{{Seller: "Ирина Н.", Store: "02_Люберцы", Sum: 54000, Earn: 1820}}}}}}
	if err = s.SaveMotivation(ctx, &a, true, user); err != nil {
		t.Fatal(err)
	}
	got, err := s.MotivationAction(ctx, a.ID)
	if err != nil || got.PublishedBy != "Мельникова" || got.PublishedAt == "" || len(got.Groups) != 2 || got.Items[0].Code != "10112" || !got.Items[1].Weight ||
		got.Widget.Image == nil || got.Widget.Image.Name != "banner.png" || got.Widget.Image.Type != "image/png" || got.Results.Data["_"].Rows[0].Earn != 1820 {
		t.Fatalf("action: %+v %v", got, err)
	}
	// A copy with the same picture gets a picture of its own.
	copied := got
	copied.ID, copied.Name, copied.Results = 0, "Копия", models.MotivationResults{}
	if err = s.SaveMotivation(ctx, &copied, false, user); err != nil {
		t.Fatal(err)
	}
	if copied.Widget.Image == nil || copied.Widget.Image.ID == picture.ID {
		t.Fatalf("copied picture: %+v", copied.Widget.Image)
	}
	if f, err := s.MotivationFile(ctx, copied.Widget.Image.ID); err != nil || string(f.Content) != "png" {
		t.Fatalf("copied file: %+v %v", f, err)
	}
	// The copy drops its picture: the file goes, the picture of the first action stays.
	copied.Widget.Image = nil
	if err = s.SaveMotivation(ctx, &copied, false, user); err != nil {
		t.Fatal(err)
	}
	var files int
	if err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM motivation_files").Scan(&files); err != nil || files != 1 {
		t.Fatalf("files: %d %v", files, err)
	}
	// Unknown stores, products or files are refused.
	bad := copied
	bad.Stores, bad.Groups = []string{uuid.NewString()}, nil
	if err = s.SaveMotivation(ctx, &bad, false, user); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("unknown store: %v", err)
	}
	bad = copied
	bad.Widget.DetailsFile = &models.MotivationFileRef{ID: uuid.NewString()}
	if err = s.SaveMotivation(ctx, &bad, false, user); !errors.Is(err, storage.ErrInvalid) {
		t.Fatalf("unknown file: %v", err)
	}
	// The draft goes, the published action stays.
	if err = s.DeleteMotivation(ctx, a.ID); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("delete published: %v", err)
	}
	if err = s.DeleteMotivation(ctx, copied.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteMotivation(ctx, copied.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("delete gone: %v", err)
	}
	// The results alone change; the widget keeps its picture.
	if err = s.SetMotivationResults(ctx, a.ID, models.MotivationResults{From: "2027-01-01", To: "2027-01-10", Mode: "template", Template: "top", Scope: "all"}, user); err != nil {
		t.Fatal(err)
	}
	if got, err = s.MotivationAction(ctx, a.ID); err != nil || got.Results.To != "2027-01-10" || got.Widget.Image == nil {
		t.Fatalf("results: %+v %v", got, err)
	}
	if list, err := s.MotivationStoreActions(ctx, "2027-01-05"); err != nil || len(list) != 1 {
		t.Fatalf("store actions: %d %v", len(list), err)
	}
	if list, err := s.MotivationStoreActions(ctx, "2027-01-11"); err != nil || len(list) != 0 {
		t.Fatalf("store actions after: %d %v", len(list), err)
	}
	// «Мой результат»: 2 cans and 1.5 kg of trout by «Соколов А.В.» in December, a receipt of another cashier and one
	// of November aside.
	receipt := func(cashier, date string, lines ...[3]any) {
		id := uuid.New()
		if _, err := s.db.ExecContext(ctx, "INSERT INTO receipts(id,date,store_id,cashier,amount) VALUES($1,$2,$3,$4,0)", id, date, moscow.ID, cashier); err != nil {
			t.Fatal(err)
		}
		for _, l := range lines {
			if _, err := s.db.ExecContext(ctx, "INSERT INTO receipt_items(receipt_id,product_id,store_id,quantity,amount) VALUES($1,$2,$3,$4,$5)", id, l[0], moscow.ID, l[1], l[2]); err != nil {
				t.Fatal(err)
			}
		}
	}
	receipt("Соколов  А.В. ", "2026-12-05 12:00", [3]any{caviar, 2, 2580}, [3]any{fish, 1.5, 3735})
	receipt("Иванова О.", "2026-12-05 13:00", [3]any{caviar, 5, 6450})
	receipt("Соколов А.В.", "2026-11-30 20:00", [3]any{caviar, 1, 1290})
	mine, err := s.MotivationMine(ctx, moscow.ID.String(), a.From, "2026-12-10", "соколов а.в.", got.Items, "g1")
	if err != nil || mine.Sum != 6315 || math.Abs(mine.Earn-(2*30+3735*0.03)) > 0.001 {
		t.Fatalf("mine: %+v %v", mine, err)
	}
}
