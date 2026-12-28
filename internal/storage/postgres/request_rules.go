package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/lib/pq"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

// ruleHits is the period the approvals of a rule are counted for.
const ruleHits = "interval '7 days'"

// requestRulePart is the part of the rules of a product a kind of the requests goes by (see models.ShelfLifeRule).
var requestRulePart = map[string]string{models.RequestMarkdown: "markdown", models.RequestReturn: "return", models.RequestWriteOff: "writeoff"}

// ruleCodes are the letters of the codes of the rules.
var ruleCodes = map[string]string{models.RequestMarkdown: "У", models.RequestReturn: "В", models.RequestWriteOff: "С"}

// RequestRulesOn tells whether the rules approve the requests and the stores choose a reason.
func (s *Storage) RequestRulesOn(ctx context.Context) (bool, error) {
	var on bool
	err := s.db.QueryRowContext(ctx, "SELECT approve_by_rules FROM shelf_life_settings").Scan(&on)
	return on, err
}

func (s *Storage) SetRequestRulesOn(ctx context.Context, on bool) error {
	return affected(s.db.ExecContext(ctx, "UPDATE shelf_life_settings SET approve_by_rules=$1", on))
}

// RequestRules reads the switch, the reasons («Другое» the last of its kind), the rules (the default one first) with
// their approvals of the last 7 days, and the variants of the discount.
func (s *Storage) RequestRules(ctx context.Context, tz string) (models.RequestRules, error) {
	out := models.RequestRules{Rules: []models.RequestRule{}}
	var discounts []byte
	if err := s.db.QueryRowContext(ctx, "SELECT approve_by_rules,discounts FROM shelf_life_settings").Scan(&out.On, &discounts); err != nil {
		return out, err
	}
	if err := json.Unmarshal(discounts, &out.Discounts); err != nil {
		return out, err
	}
	reasons, err := s.RequestReasons(ctx, "")
	if err != nil {
		return out, err
	}
	out.Reasons = reasons
	// An approval is undone when the office made the request pending again after it.
	rows, err := s.db.QueryContext(ctx, `WITH hit AS (SELECT h.rule_id,count(*) AS hits,count(*) FILTER (WHERE EXISTS(SELECT 1 FROM markdown_history u
 WHERE u.markdown_id=h.markdown_id AND u.status='pending' AND u.id>h.id)) AS undone FROM markdown_history h WHERE h.rule_id IS NOT NULL AND h.at>=`+markdownNow("$1")+`-`+ruleHits+` GROUP BY 1)
 SELECT r.id,r.kind,r.code,r.enabled,r.is_default,r.reasons,r.life,r.days,r.photo,r.max_sum::float8,r.discount,r.review,r.delay,COALESCE(hit.hits,0),COALESCE(hit.undone,0),
 EXISTS(SELECT 1 FROM markdown_history h WHERE h.rule_id=r.id) FROM request_rules r LEFT JOIN hit ON hit.rule_id=r.id ORDER BY r.kind,r.is_default DESC,r.id`, tz)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var v models.RequestRule
		if err = rows.Scan(&v.ID, &v.Kind, &v.Code, &v.Enabled, &v.Default, pq.Array(&v.Reasons), &v.Life, &v.Days, &v.Photo, &v.MaxSum, &v.Discount,
			&v.Review, &v.Delay, &v.Hits, &v.Undone, &v.Used); err != nil {
			return out, err
		}
		out.Rules = append(out.Rules, v)
	}
	return out, rows.Err()
}

// RequestReasons lists the reasons of a kind (all — when empty) with the number of the requests having them.
func (s *Storage) RequestReasons(ctx context.Context, kind string) ([]models.RequestReason, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id,r.kind,r.name,r.enabled,r.other,(SELECT count(*) FROM markdowns m WHERE m.reason_id=r.id)
 FROM request_reasons r WHERE $1='' OR r.kind=$1 ORDER BY r.kind,r.other,r.id`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.RequestReason{}
	for rows.Next() {
		var v models.RequestReason
		if err = rows.Scan(&v.ID, &v.Kind, &v.Name, &v.Enabled, &v.Other, &v.Requests); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SaveRequestReason adds a reason (id 0) or renames, hides or shows it: its kind does not change, «Другое» is not
// changed at all (a conflict). The same name in the kind is a conflict.
func (s *Storage) SaveRequestReason(ctx context.Context, id int64, in models.RequestReasonInput) error {
	if id == 0 {
		_, err := s.db.ExecContext(ctx, "INSERT INTO request_reasons(kind,name,enabled) VALUES($1,$2,$3)", in.Kind, in.Name, in.Enabled)
		return personnelError(err)
	}
	res, err := s.db.ExecContext(ctx, "UPDATE request_reasons SET name=$2,enabled=$3 WHERE id=$1 AND NOT other AND kind=$4", id, in.Name, in.Enabled, in.Kind)
	return s.changedReason(ctx, id, res, err)
}

// DeleteRequestReason removes a reason no request and no rule has (a conflict otherwise, «Другое» too).
func (s *Storage) DeleteRequestReason(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "LOCK TABLE request_rules IN SHARE MODE"); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM request_reasons r WHERE id=$1 AND NOT other AND NOT EXISTS(SELECT 1 FROM request_rules WHERE r.id=ANY(reasons))", id)
	if err = s.changedReason(ctx, id, res, err); err != nil {
		return err
	}
	return personnelError(tx.Commit())
}

// changedReason tells why nothing was changed: an unknown reason is not found, another one is a conflict.
func (s *Storage) changedReason(ctx context.Context, id int64, res sql.Result, err error) error {
	if err != nil {
		return personnelError(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	var exists bool
	if err = s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM request_reasons WHERE id=$1)", id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return storage.ErrNotFound
	}
	return storage.ErrConflict
}

// SaveRequestRule adds a rule (id 0, with the next code of its kind) or replaces it. The kind of a rule does not change;
// its reasons are of the kind and not «Другое» (invalid otherwise). There is exactly one default rule of a kind: the
// first one is the default, another one made the default replaces it, the default one stays it (a conflict otherwise).
func (s *Storage) SaveRequestRule(ctx context.Context, id int64, in models.RequestRuleInput, user int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "LOCK TABLE request_rules IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}
	var reasons int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM (SELECT id FROM request_reasons WHERE id=ANY($1) AND kind=$2 AND NOT other FOR KEY SHARE) r", pq.Array(in.Reasons), in.Kind).Scan(&reasons); err != nil {
		return err
	}
	if reasons != len(in.Reasons) {
		return storage.ErrInvalid
	}
	var current int64
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT id FROM request_rules WHERE kind=$1 AND is_default),0)", in.Kind).Scan(&current); err != nil {
		return err
	}
	if id != 0 {
		var kind string
		if err = tx.QueryRowContext(ctx, "SELECT kind FROM request_rules WHERE id=$1", id).Scan(&kind); err != nil {
			return personnelError(err)
		}
		if kind != in.Kind {
			return storage.ErrInvalid
		}
		if id == current && !in.Default {
			return storage.ErrConflict
		}
	}
	isDefault := in.Default || current == 0
	if isDefault && current != id {
		if _, err = tx.ExecContext(ctx, "UPDATE request_rules SET is_default=false WHERE id=$1", current); err != nil {
			return err
		}
	}
	args := []any{in.Enabled, isDefault, pq.Array(in.Reasons), in.Life, in.Days, in.Photo, in.MaxSum, in.Discount, in.Review, in.Delay, user}
	if id != 0 {
		_, err = tx.ExecContext(ctx, `UPDATE request_rules SET enabled=$1,is_default=$2,reasons=$3,life=$4,days=$5,photo=$6,max_sum=$7,discount=$8,review=$9,delay=$10,
 updated_by=$11,updated_at=CURRENT_TIMESTAMP WHERE id=$12`, append(args, id)...)
	} else {
		letter := ruleCodes[in.Kind]
		var number int
		if err = tx.QueryRowContext(ctx, "SELECT COALESCE(max(substr(code,$2)::int),0)+1 FROM request_rules WHERE kind=$1", in.Kind, utf8.RuneCountInString(letter)+2).Scan(&number); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO request_rules(enabled,is_default,reasons,life,days,photo,max_sum,discount,review,delay,updated_by,kind,code)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, append(args, in.Kind, fmt.Sprintf("%s-%d", letter, number))...)
	}
	if err != nil {
		return personnelError(err)
	}
	return personnelError(tx.Commit())
}

// DeleteRequestRule removes a rule that has never approved a request, is not the default one and is not chosen for a
// product or a group (a conflict otherwise); an unknown one is not found.
func (s *Storage) DeleteRequestRule(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "LOCK TABLE shelf_life_rules IN SHARE MODE"); err != nil {
		return err
	}
	var kind string
	var isDefault bool
	if err = tx.QueryRowContext(ctx, "SELECT kind,is_default FROM request_rules WHERE id=$1 FOR UPDATE", id).Scan(&kind, &isDefault); err != nil {
		return personnelError(err)
	}
	var chosen bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM shelf_life_rules WHERE rule->$1::text->>'rule'=$2::text)", requestRulePart[kind], id).Scan(&chosen); err != nil {
		return err
	}
	if isDefault || chosen {
		return storage.ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM request_rules WHERE id=$1", id); err != nil {
		return personnelError(err)
	}
	return personnelError(tx.Commit())
}

// SetDiscountVariants replaces the variants of the discount; the rules with the discount of a variant changed get the
// new one (moved: old percent -> new percent).
func (s *Storage) SetDiscountVariants(ctx context.Context, v models.DiscountVariants) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var before []byte
	if err = tx.QueryRowContext(ctx, "SELECT discounts FROM shelf_life_settings FOR UPDATE").Scan(&before); err != nil {
		return err
	}
	var old models.DiscountVariants
	if err = json.Unmarshal(before, &old); err != nil {
		return err
	}
	var from, to []int64
	for i := range min(len(old.List), len(v.List)) {
		if old.List[i].Percent != v.List[i].Percent {
			from, to = append(from, int64(old.List[i].Percent)), append(to, int64(v.List[i].Percent))
		}
	}
	if len(from) > 0 {
		if _, err = tx.ExecContext(ctx, "UPDATE request_rules r SET discount=c.new FROM unnest($1::bigint[],$2::bigint[]) AS c(old,new) WHERE r.discount=c.old", pq.Array(from), pq.Array(to)); err != nil {
			return personnelError(err)
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE shelf_life_settings SET discounts=$1::jsonb", string(raw)); err != nil {
		return personnelError(err)
	}
	return personnelError(tx.Commit())
}

// RequestFacts reads what the rules look at in the pending requests: of the ids (nil — all of them) and of the kind
// (empty — any).
func (s *Storage) RequestFacts(ctx context.Context, ids []int64, kind, tz string) ([]models.RequestFacts, error) {
	const pending = `m.status='pending' AND ($2::bigint[] IS NULL OR m.id=ANY($2::bigint[])) AND ($3='' OR m.kind=$3)`
	parts := make([]string, 0, len(requestRulePart))
	for _, v := range []struct{ kind, column string }{{models.RequestMarkdown, "markdown"}, {models.RequestReturn, "ret"}, {models.RequestWriteOff, "writeoff"}} {
		parts = append(parts, "WHEN '"+v.kind+"' THEN e."+v.column)
	}
	rows, err := s.db.QueryContext(ctx, `WITH RECURSIVE `+shelfLifeEff(`SELECT DISTINCT m.product_id AS id FROM markdowns m WHERE `+pending)+`
 SELECT m.id,m.kind,COALESCE(m.reason_id,0),m.expires-`+markdownToday("$1")+`,(SELECT count(*) FROM markdown_photos WHERE markdown_id=m.id),
 ((SELECT price FROM prices WHERE price_type=s.price_type AND product_id=m.product_id AND period<=`+markdownNow("$1")+` ORDER BY period DESC,doc_id DESC LIMIT 1)*m.quantity)::float8,
 (EXTRACT(EPOCH FROM `+markdownNow("$1")+`-m.status_at)/60)::float8,to_char(m.status_at,'YYYY-MM-DD"T"HH24:MI:SS'),m.manual,m.judged_at IS NOT NULL,
 COALESCE(p.part->>'mode',''),COALESCE((p.part->>'days')::int,0),COALESCE((p.part->>'rule')::bigint,0)
 FROM markdowns m JOIN stores s ON s.id=m.store_id LEFT JOIN eff e ON e.product_id=m.product_id
 CROSS JOIN LATERAL (SELECT CASE m.kind `+strings.Join(parts, " ")+` END AS part) p WHERE `+pending+` ORDER BY m.id`, tz, pq.Array(ids), kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.RequestFacts{}
	for rows.Next() {
		var v models.RequestFacts
		if err = rows.Scan(&v.ID, &v.Kind, &v.Reason, &v.Left, &v.Photos, &v.Sum, &v.Waits, &v.StatusAt, &v.Manual, &v.Judged, &v.Mode, &v.Days, &v.Rule); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ApproveByRule approves a pending request by the rule (nobody's change: status_by is empty); one decided, held or
// withdrawn meanwhile stays as it is (false).
func (s *Storage) ApproveByRule(ctx context.Context, id int64, rule models.RequestRule, tz string) (bool, error) {
	now := markdownNow("$1")
	res, err := s.db.ExecContext(ctx, `WITH done AS (UPDATE markdowns SET status='approved',discount=$3,status_by=NULL,status_at=`+now+`,rule_id=$4,review=$5,judged_at=`+now+`
 WHERE id=$2 AND kind=$6 AND status='pending' AND NOT manual AND judged_at IS NULL RETURNING id)
 INSERT INTO markdown_history(markdown_id,status,user_id,at,rule_id) SELECT id,'approved',NULL,`+now+`,$4 FROM done`, tz, id, rule.Discount, rule.ID, rule.Review, rule.Kind)
	if err != nil {
		return false, personnelError(err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// JudgeRequests marks the pending requests looked at by the rules and left to the office.
func (s *Storage) JudgeRequests(ctx context.Context, ids []int64, tz string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE markdowns SET judged_at="+markdownNow("$2")+" WHERE id=ANY($1::bigint[]) AND status='pending' AND judged_at IS NULL", pq.Array(ids), tz)
	return personnelError(err)
}
