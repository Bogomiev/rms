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

// «Контроль сроков годности»: the rules of a group reach its products, a task lists the products with the shelf life
// set and in stock by the rule «В задание», the dates of a position start the task and give the next control.
func TestShelfLifeTask(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	var user int64
	if err := s.db.QueryRowContext(ctx, "INSERT INTO users(name,user_token,password) VALUES('admin','admin','x') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	store := models.Store{ID: uuid.New(), PriceType: uuid.New(), PriceTypePromo: uuid.New()}
	if _, err := s.AddStore(ctx, &store); err != nil {
		t.Fatal(err)
	}
	inGroup, alone, empty, plain := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if err := s.SaveGoods(ctx, models.Goods{Items: []models.Product{
		{ID: inGroup, Code: "1", Name: "Икра горбуши"},
		{ID: alone, Code: "2", Name: "Скумбрия х/к"},
		{ID: empty, Code: "3", Name: "Икра щучья"},
		{ID: plain, Code: "4", Name: "Чай"},
	}}); err != nil {
		t.Fatal(err)
	}
	// The group — the category «Икра» of the own hierarchy (the products are found in it by their codes).
	if err := s.ReplaceProductCategories(ctx, models.ProductCategoriesInput{File: "Каталог.xlsx", Items: []models.ProductCategory{
		{Code: "1", Category: "Икра"}, {Code: "3", Category: "Икра"},
	}}); err != nil {
		t.Fatal(err)
	}
	first, err := s.ShelfLifeSetup(ctx)
	if err != nil || len(first.Groups) != 1 || first.Groups[0].Name != "Икра" || first.Groups[0].ParentID != nil {
		t.Fatalf("groups: %+v %v", first.Groups, err)
	}
	group := first.Groups[0].ID
	for product, stock := range map[uuid.UUID]int{inGroup: 5, alone: 3, empty: 0, plain: 7} {
		if _, err := s.db.ExecContext(ctx, "INSERT INTO stocks(product_id,store_id,stock) VALUES($1,$2,$3)", product, store.ID, stock); err != nil {
			t.Fatal(err)
		}
	}
	schemes, err := s.MarkdownSchemes(ctx)
	if err != nil || len(schemes) != 7 || schemes[3].Steps[1].Days == nil || *schemes[3].Steps[1].Days != 10 {
		t.Fatalf("schemes: %+v %v", schemes, err)
	}
	life := func(n int) *int { return &n }
	if err = s.SetShelfLifeRule(ctx, true, group, models.ShelfLifeRuleInput{Rule: models.ShelfLifeRule{Task: &models.ShelfLifeTaskRule{Mode: "always"},
		Return: &models.ShelfLifeReturn{Mode: "approve", Days: 10}, Markdown: &models.ShelfLifeMarkdown{Mode: "auto", Scheme: schemes[3].ID, Days: 7}}}, user); err != nil {
		t.Fatal(err)
	}
	for product, in := range map[uuid.UUID]models.ShelfLifeRuleInput{
		inGroup: {ShelfLife: life(30)},
		alone:   {ShelfLife: life(10), Rule: models.ShelfLifeRule{Task: &models.ShelfLifeTaskRule{Mode: "left", Days: 5}}},
		empty:   {ShelfLife: life(20)},
		plain:   {Rule: models.ShelfLifeRule{Task: &models.ShelfLifeTaskRule{Mode: "always"}}},
	} {
		if err = s.SetShelfLifeRule(ctx, false, product, in, user); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.SetShelfLifeRule(ctx, true, uuid.New(), models.ShelfLifeRuleInput{}, user); !errors.Is(err, storage.ErrNotFound) {
		t.Fatal("unknown group:", err)
	}
	if err = s.SetShelfLifeRule(ctx, false, plain, models.ShelfLifeRuleInput{Rule: models.ShelfLifeRule{Markdown: &models.ShelfLifeMarkdown{Mode: "approve", Scheme: 999, Days: 3}}}, user); !errors.Is(err, storage.ErrInvalid) {
		t.Fatal("unknown scheme:", err)
	}
	if err = s.DeleteMarkdownScheme(ctx, schemes[3].ID); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("scheme in use:", err)
	}
	setup, err := s.ShelfLifeSetup(ctx)
	if err != nil || len(setup.Groups) != 1 || setup.Groups[0].Rule.Markdown == nil || len(setup.Classes) != 5 || setup.TaskDue != "12:00" {
		t.Fatalf("setup: %+v %v", setup, err)
	}
	found := map[uuid.UUID]models.ShelfLifeProduct{}
	for _, p := range setup.Products {
		found[p.ID] = p
	}
	if p := found[inGroup]; p.ShelfLife == nil || *p.ShelfLife != 30 || p.ParentID == nil || *p.ParentID != group || found[alone].Rule.Task == nil {
		t.Fatalf("setup products: %+v", setup.Products)
	}

	// Many products at once: the parts given are replaced or inherited again, the others and the shelf life stay; all or
	// none of the products are changed.
	accept := models.ShelfLifeRule{Accept: &models.ShelfLifeAccept{Mode: "days", Value: 3}}
	rules := func() map[uuid.UUID]models.ShelfLifeProduct {
		v, err := s.ShelfLifeSetup(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[uuid.UUID]models.ShelfLifeProduct{}
		for _, p := range v.Products {
			out[p.ID] = p
		}
		return out
	}
	if err = s.SetShelfLifeRules(ctx, models.ShelfLifeRulesInput{Products: []uuid.UUID{alone, uuid.New()}, Set: accept}, user); !errors.Is(err, storage.ErrNotFound) || rules()[alone].Rule.Accept != nil {
		t.Fatal("unknown product among many:", err)
	}
	if err = s.SetShelfLifeRules(ctx, models.ShelfLifeRulesInput{Products: []uuid.UUID{alone}, Set: models.ShelfLifeRule{Return: &models.ShelfLifeReturn{Mode: "auto", Rule: 999}}}, user); !errors.Is(err, storage.ErrInvalid) {
		t.Fatal("unknown rule for many:", err)
	}
	if err = s.SetShelfLifeRules(ctx, models.ShelfLifeRulesInput{Products: []uuid.UUID{alone, plain}, Set: accept}, user); err != nil {
		t.Fatal(err)
	}
	if v := rules()[alone]; v.Rule.Accept == nil || v.Rule.Accept.Value != 3 || v.Rule.Task == nil || v.ShelfLife == nil || *v.ShelfLife != 10 {
		t.Fatalf("a part of many: %+v", v)
	}
	if err = s.SetShelfLifeRules(ctx, models.ShelfLifeRulesInput{Products: []uuid.UUID{alone, plain}, Clear: []string{"accept"}}, user); err != nil {
		t.Fatal(err)
	}
	if v := rules(); v[alone].Rule.Accept != nil || v[alone].Rule.Task == nil || v[plain].Rule.Accept != nil || v[plain].Rule.Task == nil {
		t.Fatalf("a part given back: %+v", v)
	}

	// The task of today: the product of the group (always) and the one never checked (left); not the one out of stock,
	// nor the one without the shelf life.
	var typeID int64
	if err = s.db.QueryRowContext(ctx, "SELECT id FROM task_types WHERE service='shelf_life'").Scan(&typeID); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	day := func(n int) string { return today.AddDate(0, 0, n).Format(time.DateOnly) }
	monday := today.AddDate(0, 0, -((int(today.Weekday())+6)%7))
	if _, err = s.db.ExecContext(ctx, `INSERT INTO task_scheduling(task_type_id,frequency,period_from,period_to,days,time,stores)
 VALUES($1,1,$2::date,$3::date,'{1,1,1,1,1,1,1}','07:00',ARRAY[$4::uuid])`, typeID, monday.Format(time.DateOnly), monday.AddDate(0, 0, 13).Format(time.DateOnly), store.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.TaskGenerate(ctx, today.Add(8*time.Hour)); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err = s.db.QueryRowContext(ctx, "SELECT id FROM tasks WHERE type_id=$1 AND store_id=$2", typeID, store.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	task, err := s.ShelfLifeTask(ctx, id, "UTC")
	if err != nil || task.Status != "new" || len(task.Items) != 2 || task.Due != day(0)+"T12:00" {
		t.Fatalf("task: %+v %v", task, err)
	}
	items := map[uuid.UUID]models.ShelfLifeTaskItem{}
	for _, v := range task.Items {
		items[v.ProductID] = v
	}
	if v := items[inGroup]; v.ShelfLife != 30 || v.Return == nil || v.Return.Days != 10 || v.Markdown == nil || v.Markdown.Mode != "auto" || len(v.Steps) != 2 || v.Stock == nil || *v.Stock != 5 || v.Last != nil {
		t.Fatalf("item of the group: %+v", v)
	}
	if v := items[alone]; v.ShelfLife != 10 || v.Return != nil || v.Markdown != nil || len(v.Steps) != 0 {
		t.Fatalf("item alone: %+v", v)
	}

	// The dates: a request of another product is invalid; the first position saved starts the task.
	other, err := s.AddMarkdown(ctx, models.MarkdownInput{Kind: "markdown", StoreID: store.ID.String(), ProductID: plain.String(), Quantity: 1, Produced: day(-20), Expires: day(5)}, user, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetShelfLifeItem(ctx, id, inGroup, []models.ShelfLifeLot{{Produced: day(-25), Quantity: 2, Action: "markdown", MarkdownID: &other}}, user, "UTC"); !errors.Is(err, storage.ErrInvalid) {
		t.Fatal("request of another product:", err)
	}
	if _, err = s.SetShelfLifeItem(ctx, id, empty, nil, user, "UTC"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatal("product not in the task:", err)
	}
	request, err := s.AddMarkdown(ctx, models.MarkdownInput{Kind: "markdown", StoreID: store.ID.String(), ProductID: inGroup.String(), Quantity: 2, Produced: day(-25), Expires: day(5)}, user, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	status, err := s.SetShelfLifeItem(ctx, id, inGroup, []models.ShelfLifeLot{{Produced: day(-25), Quantity: 2, Action: "markdown", MarkdownID: &request}, {Produced: day(-3), Quantity: 3}}, user, "UTC")
	if err != nil || status != "in_progress" {
		t.Fatal(status, err)
	}
	if _, err = s.SetShelfLifeItem(ctx, id, alone, []models.ShelfLifeLot{{Produced: day(-2), Quantity: 3}}, user, "UTC"); err != nil {
		t.Fatal(err)
	}
	task, _ = s.ShelfLifeTask(ctx, id, "UTC")
	for _, v := range task.Items {
		if v.CheckedAt == "" || v.ProductID == inGroup && (len(v.Lots) != 2 || v.Lots[0].MarkdownID == nil || *v.Lots[0].MarkdownID != request || len(v.Requests) != 1) {
			t.Fatalf("saved: %+v", v)
		}
	}

	// Tomorrow: the product «left» goes to the task once its earliest date on sale has less than five days left.
	candidates := func(n int) map[uuid.UUID]bool {
		t.Helper()
		rows, err := s.db.QueryContext(ctx, shelfLifeCandidates("$1::uuid", "$2::date"), store.ID, day(n))
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[uuid.UUID]bool{}
		for rows.Next() {
			var v uuid.UUID
			if err = rows.Scan(&v); err != nil {
				t.Fatal(err)
			}
			out[v] = true
		}
		return out
	}
	if c := candidates(1); !c[inGroup] || c[alone] || len(c) != 1 {
		t.Fatalf("tomorrow: %v", c)
	}
	if c := candidates(4); !c[alone] {
		t.Fatalf("in four days: %v", c)
	}

	report, err := s.ShelfLifeTasks(ctx, 7, "UTC")
	if err != nil || len(report.Tasks) != 1 {
		t.Fatalf("report: %+v %v", report, err)
	}
	if r := report.Tasks[0]; r.TaskID != id || r.Items != 2 || r.Checked != 2 || r.Markdown != 1 || r.Return != 0 || r.Status != "in_progress" || r.Started == "" || r.Expired != 0 {
		t.Fatalf("report row: %+v", r)
	}
}
