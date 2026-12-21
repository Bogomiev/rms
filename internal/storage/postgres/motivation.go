package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

// motivationScope is the stores of an action as kept in motivation_actions.scope.
type motivationScope struct {
	All    bool                     `json:"all,omitempty"`
	Stores []string                 `json:"stores,omitempty"`
	Groups []models.MotivationGroup `json:"groups,omitempty"`
}

// motivationItem is a product of an action as kept in motivation_actions.items (the catalog gives the rest).
type motivationItem struct {
	ProductID string             `json:"product_id"`
	Unit      string             `json:"unit"`
	Pay       map[string]float64 `json:"pay"`
}

const motivationColumns = `a.id,a.name,to_char(a.date_from,'YYYY-MM-DD'),to_char(a.date_to,'YYYY-MM-DD'),a.note,a.scope,a.items,a.widget,a.results,
 COALESCE(to_char(a.published_at,'YYYY-MM-DD"T"HH24:MI:SS'),''),COALESCE(pu.name,''),to_char(a.updated_at,'YYYY-MM-DD"T"HH24:MI:SS'),COALESCE(uu.name,'')`
const motivationFrom = ` FROM motivation_actions a LEFT JOIN users pu ON pu.id=a.published_by LEFT JOIN users uu ON uu.id=a.updated_by`

// motivationActions reads the actions of the query (motivationColumns) and fills their products from the catalog.
func (s *Storage) motivationActions(ctx context.Context, query string, args ...any) ([]models.MotivationAction, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.MotivationAction{}
	ids := map[string]bool{}
	for rows.Next() {
		var a models.MotivationAction
		var scope, items, widget, results []byte
		if err = rows.Scan(&a.ID, &a.Name, &a.From, &a.To, &a.Note, &scope, &items, &widget, &results, &a.PublishedAt, &a.PublishedBy, &a.UpdatedAt, &a.UpdatedBy); err != nil {
			return nil, err
		}
		var sc motivationScope
		var it []motivationItem
		if err = json.Unmarshal(scope, &sc); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(items, &it); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(widget, &a.Widget); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(results, &a.Results); err != nil {
			return nil, err
		}
		a.All, a.Stores, a.Groups = sc.All, sc.Stores, sc.Groups
		if a.Stores == nil {
			a.Stores = []string{}
		}
		a.Items = make([]models.MotivationItem, len(it))
		for i, v := range it {
			a.Items[i] = models.MotivationItem{ProductID: v.ProductID, Unit: v.Unit, Pay: v.Pay}
			ids[v.ProductID] = true
		}
		out = append(out, a)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return out, nil
	}
	list := make([]string, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	products := map[string]models.MotivationProduct{}
	prows, err := s.db.QueryContext(ctx, "SELECT id::text,code,name,is_weight FROM products WHERE id=ANY($1::uuid[])", pq.Array(list))
	if err != nil {
		return nil, err
	}
	defer prows.Close()
	for prows.Next() {
		var p models.MotivationProduct
		if err = prows.Scan(&p.ID, &p.Code, &p.Name, &p.Weight); err != nil {
			return nil, err
		}
		products[p.ID] = p
	}
	if err = prows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		for j := range out[i].Items {
			it := &out[i].Items[j]
			p := products[it.ProductID]
			it.Code, it.Name, it.Weight = p.Code, p.Name, p.Weight
		}
	}
	return out, nil
}

// MotivationList reads all the actions (the latest first) and the stores to choose from (the closed ones aside).
func (s *Storage) MotivationList(ctx context.Context) ([]models.MotivationAction, []models.SalesPlanStore, error) {
	actions, err := s.motivationActions(ctx, "SELECT "+motivationColumns+motivationFrom+" ORDER BY a.date_from DESC,a.id DESC")
	if err != nil {
		return nil, nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id::text,code,name FROM stores s WHERE NOT `+closedStore("s")+` ORDER BY NULLIF(substring(name from '^[0-9]+'),'')::bigint NULLS LAST,name`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	stores := []models.SalesPlanStore{}
	for rows.Next() {
		var v models.SalesPlanStore
		if err = rows.Scan(&v.ID, &v.Code, &v.Name); err != nil {
			return nil, nil, err
		}
		stores = append(stores, v)
	}
	return actions, stores, rows.Err()
}

// MotivationAction reads an action.
func (s *Storage) MotivationAction(ctx context.Context, id int64) (models.MotivationAction, error) {
	list, err := s.motivationActions(ctx, "SELECT "+motivationColumns+motivationFrom+" WHERE a.id=$1", id)
	if err != nil {
		return models.MotivationAction{}, err
	}
	if len(list) == 0 {
		return models.MotivationAction{}, storage.ErrNotFound
	}
	return list[0], nil
}

// MotivationStoreActions reads the published actions shown on a widget or with results on or after the day.
func (s *Storage) MotivationStoreActions(ctx context.Context, day string) ([]models.MotivationAction, error) {
	return s.motivationActions(ctx, "SELECT "+motivationColumns+motivationFrom+
		` WHERE a.published_at IS NOT NULL AND (a.widget->>'to'>=$1 OR a.results->>'to'>=$1) ORDER BY a.date_from,a.id`, day)
}

// SaveMotivation adds (ID 0) or replaces an action: the stores and the products must exist, the files must be uploaded
// (a file of another action is copied — an action copied with its picture). Publish publishes a draft. The products of
// the action get their code and name; the files their name and type.
func (s *Storage) SaveMotivation(ctx context.Context, a *models.MotivationAction, publish bool, user int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if a.ID != 0 {
		var one int
		if err = tx.QueryRowContext(ctx, "SELECT 1 FROM motivation_actions WHERE id=$1 FOR UPDATE", a.ID).Scan(&one); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return storage.ErrNotFound
			}
			return err
		}
	}
	stores := append([]string{}, a.Stores...)
	for _, g := range a.Groups {
		stores = append(stores, g.Stores...)
	}
	if len(stores) > 0 {
		var known int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM stores WHERE id=ANY($1::uuid[])", pq.Array(stores)).Scan(&known); err != nil {
			return err
		}
		if known != len(stores) {
			return storage.ErrInvalid
		}
	}
	if len(a.Items) > 0 {
		ids := make([]string, len(a.Items))
		for i, it := range a.Items {
			ids[i] = it.ProductID
		}
		rows, err := tx.QueryContext(ctx, "SELECT id::text,code,name,is_weight FROM products WHERE id=ANY($1::uuid[])", pq.Array(ids))
		if err != nil {
			return err
		}
		found := map[string]models.MotivationProduct{}
		for rows.Next() {
			var p models.MotivationProduct
			if err = rows.Scan(&p.ID, &p.Code, &p.Name, &p.Weight); err != nil {
				rows.Close()
				return err
			}
			found[p.ID] = p
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
		for i := range a.Items {
			p, ok := found[a.Items[i].ProductID]
			if !ok {
				return storage.ErrInvalid
			}
			a.Items[i].Code, a.Items[i].Name, a.Items[i].Weight = p.Code, p.Name, p.Weight
		}
	}
	scope, err := json.Marshal(motivationScope{All: a.All, Stores: a.Stores, Groups: a.Groups})
	if err != nil {
		return err
	}
	stored := make([]motivationItem, len(a.Items))
	for i, it := range a.Items {
		stored[i] = motivationItem{ProductID: it.ProductID, Unit: it.Unit, Pay: it.Pay}
	}
	items, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	if a.ID == 0 {
		err = tx.QueryRowContext(ctx, `INSERT INTO motivation_actions(name,date_from,date_to,note,scope,items,widget,results,published_at,published_by,updated_by)
 VALUES($1,$2::date,$3::date,$4,$5,$6,'{}','{}',CASE WHEN $7 THEN NOW() END,CASE WHEN $7 THEN $8::bigint END,$8) RETURNING id`,
			a.Name, a.From, a.To, a.Note, scope, items, publish, user).Scan(&a.ID)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE motivation_actions SET name=$2,date_from=$3::date,date_to=$4::date,note=$5,scope=$6,items=$7,
 published_at=CASE WHEN published_at IS NULL AND $8 THEN NOW() ELSE published_at END,
 published_by=CASE WHEN published_at IS NULL AND $8 THEN $9::bigint ELSE published_by END,updated_at=NOW(),updated_by=$9 WHERE id=$1`,
			a.ID, a.Name, a.From, a.To, a.Note, scope, items, publish, user)
	}
	if err != nil {
		return motivationError(err)
	}
	if err = s.saveMotivationParts(ctx, tx, a); err != nil {
		return err
	}
	return tx.Commit()
}

// SetMotivationResults replaces the results of an action (all an ended action may change).
func (s *Storage) SetMotivationResults(ctx context.Context, id int64, results models.MotivationResults, user int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var widget []byte
	if err = tx.QueryRowContext(ctx, "SELECT widget FROM motivation_actions WHERE id=$1 FOR UPDATE", id).Scan(&widget); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return storage.ErrNotFound
		}
		return err
	}
	a := models.MotivationAction{ID: id, Results: results}
	if err = json.Unmarshal(widget, &a.Widget); err != nil {
		return err
	}
	if err = s.saveMotivationParts(ctx, tx, &a); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE motivation_actions SET updated_at=NOW(),updated_by=$2 WHERE id=$1", id, user); err != nil {
		return err
	}
	return tx.Commit()
}

// saveMotivationParts takes the files of the action, removes the files it no longer refers to and writes its widget
// and results.
func (s *Storage) saveMotivationParts(ctx context.Context, tx *sql.Tx, a *models.MotivationAction) error {
	refs := []*models.MotivationFileRef{a.Widget.Image, a.Widget.DetailsFile}
	for _, f := range a.Results.Files {
		refs = append(refs, f)
	}
	kept := []string{}
	for _, ref := range refs {
		if ref == nil {
			continue
		}
		var owner sql.NullInt64
		if err := tx.QueryRowContext(ctx, "SELECT action_id,name,type FROM motivation_files WHERE id=$1::uuid", ref.ID).Scan(&owner, &ref.Name, &ref.Type); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return storage.ErrInvalid
			}
			return motivationError(err)
		}
		switch {
		case !owner.Valid:
			if _, err := tx.ExecContext(ctx, "UPDATE motivation_files SET action_id=$2 WHERE id=$1::uuid", ref.ID, a.ID); err != nil {
				return err
			}
		case owner.Int64 != a.ID:
			id := uuid.NewString()
			if _, err := tx.ExecContext(ctx, `INSERT INTO motivation_files(id,action_id,name,type,size,content)
 SELECT $2::uuid,$3,name,type,size,content FROM motivation_files WHERE id=$1::uuid`, ref.ID, id, a.ID); err != nil {
				return err
			}
			ref.ID = id
		}
		kept = append(kept, ref.ID)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM motivation_files WHERE action_id=$1 AND NOT id=ANY($2::uuid[])", a.ID, pq.Array(kept)); err != nil {
		return err
	}
	widget, err := json.Marshal(a.Widget)
	if err != nil {
		return err
	}
	results, err := json.Marshal(a.Results)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE motivation_actions SET widget=$2,results=$3 WHERE id=$1", a.ID, widget, results)
	return err
}

// DeleteMotivation removes a draft (a published action stays: ErrConflict).
func (s *Storage) DeleteMotivation(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM motivation_actions WHERE id=$1 AND published_at IS NULL", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		return nil
	}
	var published bool
	if err = s.db.QueryRowContext(ctx, "SELECT published_at IS NOT NULL FROM motivation_actions WHERE id=$1", id).Scan(&published); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return storage.ErrNotFound
		}
		return err
	}
	return storage.ErrConflict
}

// MotivationProducts searches the catalog by code or name.
func (s *Storage) MotivationProducts(ctx context.Context, query string, limit int) ([]models.MotivationProduct, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id::text,code,name,is_weight FROM products p
 WHERE NOT p.archived AND (p.code ILIKE $1 OR p.name ILIKE $1) ORDER BY p.code=$2 DESC,p.name,p.id LIMIT $3`, "%"+escapeLike(query)+"%", query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.MotivationProduct{}
	for rows.Next() {
		var v models.MotivationProduct
		if err = rows.Scan(&v.ID, &v.Code, &v.Name, &v.Weight); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// AddMotivationFile keeps an uploaded file not yet taken by an action and removes such files older than a day.
func (s *Storage) AddMotivationFile(ctx context.Context, f models.MotivationFile) (models.MotivationFileRef, error) {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM motivation_files WHERE action_id IS NULL AND created_at<NOW()-interval '1 day'"); err != nil {
		return models.MotivationFileRef{}, err
	}
	ref := models.MotivationFileRef{ID: uuid.NewString(), Name: f.Name, Type: f.Type}
	_, err := s.db.ExecContext(ctx, "INSERT INTO motivation_files(id,name,type,size,content) VALUES($1::uuid,$2,$3,$4,$5)", ref.ID, f.Name, f.Type, len(f.Content), f.Content)
	return ref, motivationError(err)
}

// MotivationFile reads a file.
func (s *Storage) MotivationFile(ctx context.Context, id string) (models.MotivationFile, error) {
	var f models.MotivationFile
	err := s.db.QueryRowContext(ctx, "SELECT name,type,content FROM motivation_files WHERE id=$1::uuid", id).Scan(&f.Name, &f.Type, &f.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return f, storage.ErrNotFound
	}
	return f, motivationError(err)
}

// MotivationStoreExists tells whether the store is known.
func (s *Storage) MotivationStoreExists(ctx context.Context, store string) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM stores WHERE id=$1::uuid)", store).Scan(&ok)
	return ok, err
}

// MotivationMine sums the lines of the receipts of the store From..To (the days of the receipts) whose cashier is the
// seller (the case, «ё» and the spaces aside) by the products of the action with the pay of the group key: the sum of
// the lines and the pay for them (unit pct — the percent of the sum, else the pay by the quantity).
func (s *Storage) MotivationMine(ctx context.Context, store, from, to, seller string, items []models.MotivationItem, key string) (models.MotivationMine, error) {
	var out models.MotivationMine
	products, units, pays := []string{}, []string{}, []float64{}
	for _, it := range items {
		if p := it.Pay[key]; p > 0 {
			products, units, pays = append(products, it.ProductID), append(units, it.Unit), append(pays, p)
		}
	}
	if len(products) == 0 {
		return out, nil
	}
	err := s.db.QueryRowContext(ctx, `WITH i AS (SELECT * FROM unnest($5::uuid[],$6::text[],$7::float8[]) AS t(product_id,unit,pay))
 SELECT COALESCE(sum(ri.amount),0)::float8,
  COALESCE(sum(CASE WHEN i.unit='pct' THEN ri.amount*i.pay::numeric/100 ELSE ri.quantity*i.pay::numeric END),0)::float8
 FROM receipts r JOIN receipt_items ri ON ri.receipt_id=r.id JOIN i ON i.product_id=ri.product_id
 WHERE r.store_id=$1::uuid AND r.date>=$2::date AND r.date<$3::date+1
  AND regexp_replace(translate(lower(btrim(r.cashier)),'ё','е'),'\s+',' ','g')=regexp_replace(translate(lower(btrim($4)),'ё','е'),'\s+',' ','g')`,
		store, from, to, seller, pq.Array(products), pq.Array(units), pq.Array(pays)).Scan(&out.Sum, &out.Earn)
	return out, err
}

func motivationError(err error) error {
	var p *pq.Error
	if errors.As(err, &p) {
		switch p.Code {
		case "23505", "23503":
			return storage.ErrConflict
		case "23514", "22P02", "22007", "22008":
			return storage.ErrInvalid
		}
	}
	return err
}
