package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

// shelfLifeEff gives the CTEs (after WITH RECURSIVE) of the rules in force of the products of the query products (a
// column id): slc — the groups of the own hierarchy above every product (found by its code) with their depth — its
// own node 1, then the product group, then the category; sls — the rules of the product (depth 0) and of the groups;
// eff(product_id,shelf_life,task,ret,markdown,writeoff) — the shelf life of the product and every part of the rules from the
// nearest place it is set (NULL — nowhere).
func shelfLifeEff(products string) string {
	part := func(k string) string {
		return `(SELECT s.rule->'` + k + `' FROM sls s WHERE s.product_id=b.id AND jsonb_typeof(s.rule->'` + k + `')='object' ORDER BY s.depth LIMIT 1)`
	}
	return `slb AS (` + products + `),
 slp AS (SELECT p.id,c.category,c.grp,c.subgroup FROM products p JOIN slb ON slb.id=p.id JOIN product_categories c ON c.code=p.code),
 slc(product_id,category,grp,subgroup,depth) AS (SELECT id,category,grp,subgroup,1 FROM slp
  UNION ALL SELECT id,category,grp,'',2 FROM slp WHERE grp<>'' AND subgroup<>''
  UNION ALL SELECT id,category,'','',1+(grp<>'')::int+(subgroup<>'')::int FROM slp WHERE grp<>'' OR subgroup<>''),
 sls AS (SELECT r.product_id,0 AS depth,r.rule FROM shelf_life_rules r JOIN slb ON slb.id=r.product_id
  UNION ALL SELECT c.product_id,c.depth,r.rule FROM slc c JOIN shelf_life_rules r ON r.category=c.category AND r.grp=c.grp AND r.subgroup=c.subgroup),
 eff AS (SELECT b.id AS product_id,(SELECT shelf_life FROM shelf_life_rules WHERE product_id=b.id) AS shelf_life,` +
		part("task") + ` AS task,` + part("return") + ` AS ret,` + part("markdown") + ` AS markdown,` + part("writeoff") + ` AS writeoff FROM slb b)`
}

// shelfLifeOnSale is true for a date of a lot l still on sale: some left, no request or a markdown.
const shelfLifeOnSale = `l.quantity>0 AND (l.action IS NULL OR l.action='markdown')`

// shelfLifeCandidates is the query of the products a task «Контроль сроков годности» of the store lists on the day:
// with the shelf life set, in stock in the store, not archived, and by the rule «В задание» always or when the shelf
// life left of the earliest date on sale at the last control of the store is below the days of the rule (a product
// never checked, or with nothing left on sale then, too — its dates are not known).
func shelfLifeCandidates(store, day string) string {
	last := `SELECT i.task_id FROM shelf_life_task_items i JOIN tasks t ON t.id=i.task_id WHERE t.store_id=` + store +
		` AND i.product_id=e.product_id AND i.checked_at IS NOT NULL AND t.start<` + day + ` ORDER BY i.checked_at DESC LIMIT 1`
	return `WITH RECURSIVE ` + shelfLifeEff(`SELECT product_id AS id FROM shelf_life_rules WHERE shelf_life IS NOT NULL`) + `
 SELECT e.product_id FROM eff e JOIN products p ON p.id=e.product_id AND NOT p.archived
 WHERE EXISTS(SELECT 1 FROM stocks k WHERE k.store_id=` + store + ` AND k.product_id=e.product_id AND k.stock>0)
 AND (e.task->>'mode'='always' OR e.task->>'mode'='left' AND COALESCE((SELECT min(l.produced) FROM shelf_life_lots l
  WHERE l.task_id=(` + last + `) AND l.product_id=e.product_id AND ` + shelfLifeOnSale + `)+e.shelf_life-` + day + `<(e.task->>'days')::int,true))`
}

// shelfLifeWork is true when a task «Контроль сроков годности» of the store would list anything on the day.
func shelfLifeWork(store, day string) string {
	return "EXISTS(" + shelfLifeCandidates(store, day) + ")"
}

// fillShelfLifeItems fixes the positions of the new tasks «Контроль сроков годности» of the day that have none yet.
func fillShelfLifeItems(ctx context.Context, tx *sql.Tx, day, next string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO shelf_life_task_items(task_id,product_id)
 SELECT t.id,c.product_id FROM tasks t JOIN task_types tt ON tt.id=t.type_id AND tt.service='shelf_life'
 CROSS JOIN LATERAL (`+shelfLifeCandidates("t.store_id", "$1::date")+`) c
 WHERE t.start>=$1::timestamp AND t.start<$2::timestamp AND t.status='new' AND NOT EXISTS(SELECT 1 FROM shelf_life_task_items i WHERE i.task_id=t.id)`, day, next)
	return personnelError(err)
}

func nullID(v uuid.NullUUID) *uuid.UUID {
	if !v.Valid || v.UUID == uuid.Nil {
		return nil
	}
	return &v.UUID
}

// ShelfLifeSetup reads the section «Настройка сроков годности»: the settings, the schemes, every group of the own
// hierarchy (loaded in the administration) and the products of the assortment (in stock in a store, or with rules of their own), not archived nor
// inactive, with their storage group.
func (s *Storage) ShelfLifeSetup(ctx context.Context) (models.ShelfLifeSetup, error) {
	out := models.ShelfLifeSetup{Schemes: []models.MarkdownScheme{}, Groups: []models.ShelfLifeGroup{}, Products: []models.ShelfLifeProduct{}}
	settings, err := s.ShelfLifeSettings(ctx)
	if err != nil {
		return out, err
	}
	out.ShelfLifeSettings = settings
	if out.Schemes, err = s.MarkdownSchemes(ctx); err != nil {
		return out, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+categoryNode("n")+`,`+categoryParent("n")+`,'',`+categoryName("n")+`,`+categoryLevel("n")+`,COALESCE(r.rule,'{}')
 FROM (`+categoryNodes+`) n LEFT JOIN shelf_life_rules r ON r.category=n.category AND r.grp=n.grp AND r.subgroup=n.subgroup
 ORDER BY 5,4`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var v models.ShelfLifeGroup
		var parent uuid.NullUUID
		var rule []byte
		if err = rows.Scan(&v.ID, &parent, &v.Code, &v.Name, &v.Level, &rule); err == nil {
			err = json.Unmarshal(rule, &v.Rule)
		}
		if err != nil {
			rows.Close()
			return out, err
		}
		v.ParentID = nullID(parent)
		out.Groups = append(out.Groups, v)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return out, err
	}
	// The group of a product — its node of the own hierarchy (none — not in it).
	rows, err = s.db.QueryContext(ctx, productGroups+`SELECT p.id,pg.hierarchy_id,COALESCE(p.code,''),COALESCE(p.name,''),p.is_weight,COALESCE(g.name,''),r.shelf_life,COALESCE(r.rule,'{}')
 FROM products p LEFT JOIN pg ON pg.product_id=p.id LEFT JOIN storage_groups g ON g.id=pg.storage_group_id
 LEFT JOIN shelf_life_rules r ON r.product_id=p.id
 WHERE NOT p.archived AND NOT p.inactive AND (r.id IS NOT NULL OR p.id IN (`+activeProducts+`)) ORDER BY p.name,p.id`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var v models.ShelfLifeProduct
		var parent uuid.NullUUID
		var life sql.NullInt64
		var rule []byte
		if err = rows.Scan(&v.ID, &parent, &v.Code, &v.Name, &v.IsWeight, &v.StorageGroup, &life, &rule); err == nil {
			err = json.Unmarshal(rule, &v.Rule)
		}
		if err != nil {
			return out, err
		}
		v.ParentID = nullID(parent)
		if life.Valid {
			n := int(life.Int64)
			v.ShelfLife = &n
		}
		out.Products = append(out.Products, v)
	}
	return out, rows.Err()
}

// ShelfLifeSettings reads the classes of the shelf life and the time the store task is due by.
func (s *Storage) ShelfLifeSettings(ctx context.Context) (models.ShelfLifeSettings, error) {
	var v models.ShelfLifeSettings
	var classes []byte
	if err := s.db.QueryRowContext(ctx, "SELECT classes,to_char(task_due,'HH24:MI') FROM shelf_life_settings").Scan(&classes, &v.TaskDue); err != nil {
		return v, err
	}
	err := json.Unmarshal(classes, &v.Classes)
	return v, err
}

// SetShelfLifeSettings replaces the classes and the time the store task is due by.
func (s *Storage) SetShelfLifeSettings(ctx context.Context, v models.ShelfLifeSettings) error {
	classes, err := json.Marshal(v.Classes)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "UPDATE shelf_life_settings SET classes=$1,task_due=$2::time", classes, v.TaskDue)
	return personnelError(err)
}

// MarkdownSchemes reads the schemes of the markdown in the order they were made.
func (s *Storage) MarkdownSchemes(ctx context.Context) ([]models.MarkdownScheme, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,steps FROM markdown_schemes ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.MarkdownScheme{}
	for rows.Next() {
		var v models.MarkdownScheme
		var steps []byte
		if err = rows.Scan(&v.ID, &steps); err == nil {
			err = json.Unmarshal(steps, &v.Steps)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SaveMarkdownScheme adds a scheme (id 0) or replaces its steps; an unknown one is not found.
func (s *Storage) SaveMarkdownScheme(ctx context.Context, v models.MarkdownScheme) (models.MarkdownScheme, error) {
	steps, err := json.Marshal(v.Steps)
	if err != nil {
		return v, err
	}
	if v.ID == 0 {
		err = s.db.QueryRowContext(ctx, "INSERT INTO markdown_schemes(steps) VALUES($1) RETURNING id", steps).Scan(&v.ID)
	} else {
		err = s.db.QueryRowContext(ctx, "UPDATE markdown_schemes SET steps=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1 RETURNING id", v.ID, steps).Scan(&v.ID)
	}
	return v, personnelError(err)
}

// DeleteMarkdownScheme removes a scheme no rule uses (a conflict otherwise); an unknown one is not found.
func (s *Storage) DeleteMarkdownScheme(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "LOCK TABLE shelf_life_rules IN SHARE MODE"); err != nil {
		return err
	}
	var used bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM shelf_life_rules WHERE rule->'markdown'->>'scheme'=$1::text)", id).Scan(&used); err != nil {
		return err
	}
	if used {
		return storage.ErrConflict
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM markdown_schemes WHERE id=$1", id)
	if err != nil {
		return personnelError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return storage.ErrNotFound
	}
	return tx.Commit()
}

// SetShelfLifeRule replaces the rules of a group of the own hierarchy (group; its node id) or of a product: no parts
// and no shelf life remove them. An unknown group or product is not found; a scheme or a rule of the approval not in the
// book is invalid.
func (s *Storage) SetShelfLifeRule(ctx context.Context, group bool, id uuid.UUID, in models.ShelfLifeRuleInput, user int64) error {
	rule, err := json.Marshal(in.Rule)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The place of the rules: the product, or the names of the group (a node of the hierarchy as it is loaded now).
	where, conflict, columns, args := "product_id=$1", "(product_id) WHERE product_id IS NOT NULL", "product_id", []any{id}
	if group {
		var cat, grp, sub string
		err = tx.QueryRowContext(ctx, `SELECT n.category,n.grp,n.subgroup FROM (`+categoryNodes+`) n WHERE `+categoryNode("n")+`=$1`, id).Scan(&cat, &grp, &sub)
		if errors.Is(err, sql.ErrNoRows) {
			return storage.ErrNotFound
		}
		if err != nil {
			return err
		}
		where, conflict, columns, args = "category=$1 AND grp=$2 AND subgroup=$3", "(category,grp,subgroup) WHERE category IS NOT NULL", "category,grp,subgroup", []any{cat, grp, sub}
	} else {
		var exists bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM products WHERE id=$1)", id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return storage.ErrNotFound
		}
	}
	if err = checkShelfLifeRule(ctx, tx, in.Rule); err != nil {
		return err
	}
	if string(rule) == "{}" && in.ShelfLife == nil {
		_, err = tx.ExecContext(ctx, "DELETE FROM shelf_life_rules WHERE "+where, args...)
	} else {
		n := len(args)
		marks := make([]string, n)
		for i := range marks {
			marks[i] = fmt.Sprintf("$%d", i+1)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO shelf_life_rules(`+columns+`,shelf_life,rule,updated_by) VALUES(`+strings.Join(marks, ",")+fmt.Sprintf(",$%d,$%d,$%d)", n+1, n+2, n+3)+`
 ON CONFLICT `+conflict+` DO UPDATE SET shelf_life=EXCLUDED.shelf_life,rule=EXCLUDED.rule,updated_by=EXCLUDED.updated_by,updated_at=CURRENT_TIMESTAMP`,
			append(args, in.ShelfLife, rule, user)...)
	}
	if err != nil {
		return personnelError(err)
	}
	return personnelError(tx.Commit())
}

// SetShelfLifeRules changes some parts of the rules of many products in one transaction: all of them or none. An unknown
// product is not found; a scheme or a rule of the approval not in the book is invalid.
func (s *Storage) SetShelfLifeRules(ctx context.Context, in models.ShelfLifeRulesInput, user int64) error {
	set, err := json.Marshal(in.Set)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ids := make([]string, len(in.Products))
	for i, id := range in.Products {
		ids[i] = id.String()
	}
	var known int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM products WHERE id=ANY($1::uuid[])", pq.Array(ids)).Scan(&known); err != nil {
		return err
	}
	if known != len(ids) {
		return storage.ErrNotFound
	}
	if err = checkShelfLifeRule(ctx, tx, in.Set); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO shelf_life_rules(product_id,rule,updated_by) SELECT id,$2::jsonb,$4 FROM unnest($1::uuid[]) id ORDER BY id
 ON CONFLICT (product_id) WHERE product_id IS NOT NULL DO UPDATE SET rule=(shelf_life_rules.rule-$3::text[])||EXCLUDED.rule,updated_by=EXCLUDED.updated_by,updated_at=CURRENT_TIMESTAMP`,
		pq.Array(ids), string(set), pq.Array(append([]string{}, in.Clear...)), user); err != nil {
		return personnelError(err)
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM shelf_life_rules WHERE product_id=ANY($1::uuid[]) AND rule='{}'::jsonb AND shelf_life IS NULL", pq.Array(ids)); err != nil {
		return err
	}
	return personnelError(tx.Commit())
}

// checkShelfLifeRule tells whether the scheme and the rules of the approval chosen in the parts are in the book (invalid
// otherwise) and keeps them till the end of the transaction.
func checkShelfLifeRule(ctx context.Context, tx *sql.Tx, r models.ShelfLifeRule) error {
	if r.Markdown != nil && r.Markdown.Scheme != 0 {
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM markdown_schemes WHERE id=$1 FOR KEY SHARE)", r.Markdown.Scheme).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return storage.ErrInvalid
		}
	}
	for kind, chosen := range chosenRules(r) {
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM request_rules WHERE id=$1 AND kind=$2 FOR KEY SHARE)", chosen, kind).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return storage.ErrInvalid
		}
	}
	return nil
}

// chosenRules gives the rules of the automatic approval chosen in the parts, by the kind of the request.
func chosenRules(r models.ShelfLifeRule) map[string]int64 {
	out := map[string]int64{}
	if r.Markdown != nil && r.Markdown.Rule != 0 {
		out[models.RequestMarkdown] = r.Markdown.Rule
	}
	if r.Return != nil && r.Return.Rule != 0 {
		out[models.RequestReturn] = r.Return.Rule
	}
	if r.Writeoff != nil && r.Writeoff.Rule != 0 {
		out[models.RequestWriteOff] = r.Writeoff.Rule
	}
	return out
}

// shelfLifeTaskHeader reads the task and tells whether it is a task «Контроль сроков годности» (not found otherwise).
func (s *Storage) shelfLifeTaskHeader(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id int64, tz string, lock bool) (models.ShelfLifeTask, error) {
	v := models.ShelfLifeTask{TaskID: id, Items: []models.ShelfLifeTaskItem{}}
	var service string
	forUpdate := ""
	if lock {
		forUpdate = " FOR UPDATE OF t"
	}
	err := q.QueryRowContext(ctx, `SELECT t.status,to_char(t.start,'YYYY-MM-DD"T"HH24:MI:SS'),to_char(t.start::date+c.task_due,'YYYY-MM-DD"T"HH24:MI'),
 to_char(`+markdownToday("$2")+`,'YYYY-MM-DD'),tt.service,st.id,COALESCE(st.name,''),COALESCE(st.address,'')
 FROM tasks t JOIN task_types tt ON tt.id=t.type_id JOIN stores st ON st.id=t.store_id CROSS JOIN shelf_life_settings c WHERE t.id=$1`+forUpdate, id, tz).
		Scan(&v.Status, &v.Start, &v.Due, &v.Today, &service, &v.StoreID, &v.StoreName, &v.StoreAddress)
	if err != nil {
		return v, personnelError(err)
	}
	if service != models.TaskServiceShelfLife {
		return v, storage.ErrNotFound
	}
	return v, nil
}

// ShelfLifeTask reads the store screen of a task «Контроль сроков годности» (see models.ShelfLifeTaskItem), the
// positions by storage group and name.
func (s *Storage) ShelfLifeTask(ctx context.Context, id int64, tz string) (models.ShelfLifeTask, error) {
	v, err := s.shelfLifeTaskHeader(ctx, s.db, id, tz, false)
	if err != nil {
		return v, err
	}
	rows, err := s.db.QueryContext(ctx, productGroups[:len(productGroups)-1]+`,
 `+shelfLifeEff(`SELECT product_id AS id FROM shelf_life_task_items WHERE task_id=$1`)+`
 SELECT i.product_id,COALESCE(p.code,''),COALESCE(p.name,''),p.is_weight,p.marking_type NOT IN ('','БезОсобенностейУчета'),
 COALESCE((SELECT barcode FROM product_barcodes WHERE product_id=i.product_id ORDER BY is_base DESC,position LIMIT 1),''),
 COALESCE(g.name,''),(SELECT stock::float8 FROM stocks WHERE store_id=t.store_id AND product_id=i.product_id),
 COALESCE((SELECT sum(ri.quantity)::float8/4 FROM receipt_items ri JOIN receipts r ON r.id=ri.receipt_id
  WHERE ri.store_id=t.store_id AND ri.product_id=i.product_id AND r.date>=`+markdownToday("$2")+`-28),0),
 (SELECT price::float8 FROM prices WHERE price_type=st.price_type AND product_id=i.product_id AND period<=`+markdownNow("$2")+` ORDER BY period DESC LIMIT 1),
 COALESCE(e.shelf_life,0),e.ret,e.markdown,(SELECT steps FROM markdown_schemes WHERE id::text=e.markdown->>'scheme'),i.source,
 COALESCE(to_char(i.checked_at,'YYYY-MM-DD"T"HH24:MI'),''),
 to_char(lc.checked_at,'YYYY-MM-DD'),to_char(lp.produced,'YYYY-MM-DD'),lp.quantity::float8,
 COALESCE((SELECT jsonb_agg(jsonb_build_object('produced',to_char(l.produced,'YYYY-MM-DD'),'quantity',l.quantity,'action',l.action,'markdown_id',l.markdown_id) ORDER BY l.produced)
  FROM shelf_life_lots l WHERE l.task_id=i.task_id AND l.product_id=i.product_id),'[]'),
 COALESCE((SELECT jsonb_agg(jsonb_build_object('id',m.id,'kind',m.kind,'status',m.status,'quantity',m.quantity,'produced',to_char(m.produced,'YYYY-MM-DD'),
  'created',to_char(m.created_at,'YYYY-MM-DD'),'discount',m.discount) ORDER BY m.created_at DESC,m.id DESC)
  FROM markdowns m WHERE m.store_id=t.store_id AND m.product_id=i.product_id AND m.created_at>=`+markdownToday("$2")+`-30),'[]')
 FROM shelf_life_task_items i JOIN tasks t ON t.id=i.task_id JOIN stores st ON st.id=t.store_id JOIN products p ON p.id=i.product_id
 LEFT JOIN eff e ON e.product_id=i.product_id LEFT JOIN pg ON pg.product_id=i.product_id LEFT JOIN storage_groups g ON g.id=pg.storage_group_id
 LEFT JOIN LATERAL (SELECT li.task_id,li.checked_at FROM shelf_life_task_items li JOIN tasks lt ON lt.id=li.task_id
  WHERE lt.store_id=t.store_id AND li.product_id=i.product_id AND li.checked_at IS NOT NULL AND lt.start<t.start ORDER BY li.checked_at DESC LIMIT 1) lc ON true
 LEFT JOIN LATERAL (SELECT l.produced,l.quantity FROM shelf_life_lots l WHERE l.task_id=lc.task_id AND l.product_id=i.product_id AND `+shelfLifeOnSale+`
  ORDER BY l.produced LIMIT 1) lp ON true
 WHERE i.task_id=$1 ORDER BY g.id NULLS LAST,p.name,i.product_id`, id, tz)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		var item models.ShelfLifeTaskItem
		var ret, markdown, steps, lots, requests []byte
		var lastDate, lastProduced sql.NullString
		var lastQuantity sql.NullFloat64
		if err = rows.Scan(&item.ProductID, &item.Code, &item.Name, &item.IsWeight, &item.Marked, &item.Barcode, &item.StorageGroup, &item.Stock, &item.SalesWeek, &item.Price,
			&item.ShelfLife, &ret, &markdown, &steps, &item.Source, &item.CheckedAt, &lastDate, &lastProduced, &lastQuantity, &lots, &requests); err != nil {
			return v, err
		}
		for _, part := range []struct {
			raw []byte
			to  any
		}{{ret, &item.Return}, {markdown, &item.Markdown}, {steps, &item.Steps}, {lots, &item.Lots}, {requests, &item.Requests}} {
			if len(part.raw) > 0 {
				if err = json.Unmarshal(part.raw, part.to); err != nil {
					return v, err
				}
			}
		}
		if item.Steps == nil {
			item.Steps = []models.MarkdownStep{}
		}
		if lastDate.Valid && lastProduced.Valid {
			item.Last = &models.ShelfLifeLast{Date: lastDate.String, Produced: lastProduced.String, Quantity: lastQuantity.Float64}
		}
		v.Items = append(v.Items, item)
	}
	return v, rows.Err()
}

// SetShelfLifeItem saves the dates of a position of an open task «Контроль сроков годности» and marks it checked; the
// first position saved starts a new task on behalf of the user. A request given to a date is one of the store of the
// task, of the product and of the kind of the action (invalid otherwise); a position not in the task is not found.
func (s *Storage) SetShelfLifeItem(ctx context.Context, id int64, product uuid.UUID, lots []models.ShelfLifeLot, user int64, tz string) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	task, err := s.shelfLifeTaskHeader(ctx, tx, id, tz, true)
	if err != nil {
		return "", err
	}
	if task.Status != "new" && task.Status != "in_progress" {
		return "", storage.ErrInvalid
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM shelf_life_task_items WHERE task_id=$1 AND product_id=$2)", id, product).Scan(&exists); err != nil {
		return "", err
	}
	if !exists {
		return "", storage.ErrNotFound
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM shelf_life_lots WHERE task_id=$1 AND product_id=$2", id, product); err != nil {
		return "", err
	}
	for _, l := range lots {
		if l.MarkdownID != nil {
			var ok bool
			if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM markdowns WHERE id=$1 AND store_id=$2 AND product_id=$3 AND kind=$4)", *l.MarkdownID, task.StoreID, product, l.Action).Scan(&ok); err != nil {
				return "", err
			}
			if !ok {
				return "", storage.ErrInvalid
			}
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO shelf_life_lots(task_id,product_id,produced,quantity,action,markdown_id) VALUES($1,$2,$3::date,$4,NULLIF($5,''),$6)",
			id, product, l.Produced, l.Quantity, l.Action, l.MarkdownID); err != nil {
			return "", personnelError(err)
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE shelf_life_task_items SET checked_by=$3,checked_at="+markdownNow("$4")+" WHERE task_id=$1 AND product_id=$2", id, product, user, tz); err != nil {
		return "", err
	}
	status := task.Status
	if status == "new" {
		status = "in_progress"
		if _, err = tx.ExecContext(ctx, "UPDATE tasks SET status='in_progress' WHERE id=$1", id); err != nil {
			return "", personnelError(err)
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO task_status_history(period,task_id,user_id,status) VALUES(clock_timestamp(),$1,$2,'in_progress')", id, user); err != nil {
			return "", personnelError(err)
		}
	}
	return status, personnelError(tx.Commit())
}

// ShelfLifeTasks reads the tasks «Контроль сроков годности» of the last days (today and days before).
func (s *Storage) ShelfLifeTasks(ctx context.Context, days int, tz string) (models.ShelfLifeTasks, error) {
	out := models.ShelfLifeTasks{Tasks: []models.ShelfLifeTaskRow{}}
	if err := s.db.QueryRowContext(ctx, "SELECT to_char("+markdownToday("$1")+",'YYYY-MM-DD'),to_char(task_due,'HH24:MI') FROM shelf_life_settings", tz).Scan(&out.Today, &out.TaskDue); err != nil {
		return out, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT t.id,st.id,COALESCE(st.code,''),COALESCE(st.name,''),to_char(t.start,'YYYY-MM-DD'),t.manual,t.status,
 COALESCE((SELECT to_char(min(i.checked_at),'HH24:MI') FROM shelf_life_task_items i WHERE i.task_id=t.id),''),
 COALESCE((SELECT to_char(max(h.period),'YYYY-MM-DD"T"HH24:MI') FROM task_status_history h WHERE h.task_id=t.id AND h.status='completed'),''),
 (SELECT count(*) FROM shelf_life_task_items i WHERE i.task_id=t.id),
 (SELECT count(*) FROM shelf_life_task_items i WHERE i.task_id=t.id AND i.checked_at IS NOT NULL),
 (SELECT count(*) FROM shelf_life_lots l JOIN shelf_life_rules r ON r.product_id=l.product_id WHERE l.task_id=t.id AND l.quantity>0 AND l.produced+r.shelf_life<t.start::date),
 (SELECT count(*) FROM shelf_life_lots l WHERE l.task_id=t.id AND l.action='return'),
 (SELECT count(*) FROM shelf_life_lots l WHERE l.task_id=t.id AND l.action='markdown'),
 (SELECT count(*) FROM shelf_life_lots l WHERE l.task_id=t.id AND l.action='writeoff')
 FROM tasks t JOIN task_types tt ON tt.id=t.type_id AND tt.service='shelf_life' JOIN stores st ON st.id=t.store_id
 WHERE t.start>=`+markdownToday("$1")+`-$2::int AND t.start<`+markdownToday("$1")+`+1 ORDER BY t.start DESC,st.name,t.id`, tz, days)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var v models.ShelfLifeTaskRow
		if err = rows.Scan(&v.TaskID, &v.StoreID, &v.StoreCode, &v.StoreName, &v.Date, &v.Manual, &v.Status, &v.Started, &v.Finished,
			&v.Items, &v.Checked, &v.Expired, &v.Return, &v.Markdown, &v.Writeoff); err != nil {
			return out, err
		}
		out.Tasks = append(out.Tasks, v)
	}
	return out, rows.Err()
}
