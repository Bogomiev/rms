package postgres

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/lib/pq"
	"rms/internal/domain/models"
	"rms/internal/storage"
)

// The wall clock and the day of the scheduler timezone ($tz is its name).
func markdownNow(tz string) string   { return "(CURRENT_TIMESTAMP AT TIME ZONE " + tz + ")" }
func markdownToday(tz string) string { return markdownNow(tz) + "::date" }

const markdownColumns = `m.id,m.store_id::text,s.code,s.name,m.product_id::text,COALESCE(p.code,''),COALESCE(p.name,''),
 COALESCE((SELECT barcode FROM product_barcodes WHERE product_id=m.product_id ORDER BY is_base DESC,position LIMIT 1),''),COALESCE(p.is_weight,false),
 (SELECT (price::numeric(30,2))::text FROM prices WHERE price_type=s.price_type AND product_id=m.product_id AND period<=(CURRENT_TIMESTAMP AT TIME ZONE $1) ORDER BY period DESC,doc_id DESC LIMIT 1),
 m.quantity::float8,to_char(m.produced,'YYYY-MM-DD'),to_char(m.expires,'YYYY-MM-DD'),m.shelf_life,m.comment,m.status,m.discount,
 cu.name,to_char(m.created_at,'YYYY-MM-DD"T"HH24:MI:SS'),COALESCE(su.name,''),to_char(m.status_at,'YYYY-MM-DD"T"HH24:MI:SS'),
 COALESCE((SELECT string_agg(id::text,',' ORDER BY created_at,id) FROM markdown_photos WHERE markdown_id=m.id),''),
 m.kind,COALESCE(rn.name,m.reason),m.decision,COALESCE(ku.name,''),COALESCE(to_char(m.checked_at,'YYYY-MM-DD"T"HH24:MI:SS'),''),m.manual,
 COALESCE((SELECT array_agg(mark ORDER BY mark) FROM markdown_marks WHERE markdown_id=m.id),'{}'),
 COALESCE(p.marking_type NOT IN ('','БезОсобенностейУчета'),false),
 COALESCE(m.return_request_id::text,''),CASE WHEN m.return_request_id IS NULL THEN m.document ELSE COALESCE(rr.number,'') END,COALESCE(rr.status,''),
 CASE WHEN m.return_request_id IS NULL THEN -1 ELSE COALESCE((SELECT q.status FROM message_queue q WHERE q.task_handler='return_request'
  AND q.payload->>'id'=m.return_request_id::text ORDER BY q.id DESC LIMIT 1),-1) END,
 COALESCE(ar.code,''),COALESCE(m.review,true),m.judged_at IS NOT NULL`
const markdownFrom = ` FROM markdowns m JOIN stores s ON s.id=m.store_id LEFT JOIN products p ON p.id=m.product_id
 JOIN users cu ON cu.id=m.created_by LEFT JOIN users su ON su.id=m.status_by LEFT JOIN users ku ON ku.id=m.checked_by
 LEFT JOIN return_request rr ON rr.id=m.return_request_id LEFT JOIN request_reasons rn ON rn.id=m.reason_id LEFT JOIN request_rules ar ON ar.id=m.rule_id`

func scanMarkdown(row interface{ Scan(...any) error }) (models.Markdown, error) {
	var v models.Markdown
	var photos string
	var discount sql.NullInt64
	var marks pq.StringArray
	var queue int
	err := row.Scan(&v.ID, &v.StoreID, &v.StoreCode, &v.StoreName, &v.ProductID, &v.Code, &v.Name, &v.Barcode, &v.IsWeight, &v.Price,
		&v.Quantity, &v.Produced, &v.Expires, &v.ShelfLife, &v.Comment, &v.Status, &discount,
		&v.CreatedBy, &v.CreatedAt, &v.StatusBy, &v.StatusAt, &photos, &v.Kind, &v.Reason, &v.Decision, &v.CheckedBy, &v.CheckedAt, &v.Manual, &marks, &v.Marked,
		&v.ReturnRequestID, &v.Document, &v.ReturnStatus, &queue, &v.Rule, &v.Review, &v.Judged)
	v.ReturnQueue = queueStates[queue]
	v.Marks = []string(marks)
	if v.Marks == nil {
		v.Marks = []string{}
	}
	if discount.Valid {
		d := int(discount.Int64)
		v.Discount = &d
	}
	v.Photos = []string{}
	if photos != "" {
		v.Photos = strings.Split(photos, ",")
	}
	return v, err
}

// Markdowns lists the requests of a kind of a store: pending and approved ones and those finished, rejected or withdrawn
// today, the most urgent first. Returns and write-offs sent (done) stay for a week, a return sent stays until 1C gives
// the number of its document.
func (s *Storage) Markdowns(ctx context.Context, store, kind string, tz string) ([]models.Markdown, error) {
	where, args := " WHERE m.store_id=$2::uuid AND m.kind=$3 AND (m.status IN ('pending','approved') OR m.status_at::date="+markdownToday("$1")+
		" OR (m.kind<>'markdown' AND m.status='done' AND (m.status_at::date>"+markdownToday("$1")+"-7 OR (m.return_request_id IS NOT NULL AND rr.number IS NULL AND rr.status NOT IN ('CANCELLED','COMPLETED')))))", []any{tz, store, kind}
	rows, err := s.db.QueryContext(ctx, "SELECT "+markdownColumns+markdownFrom+where+" ORDER BY m.expires,m.id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Markdown{}
	for rows.Next() {
		v, err := scanMarkdown(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Storage) Markdown(ctx context.Context, id int64, tz string) (models.Markdown, error) {
	v, err := scanMarkdown(s.db.QueryRowContext(ctx, "SELECT "+markdownColumns+markdownFrom+" WHERE m.id=$2", tz, id))
	return v, personnelError(err)
}

// MarkdownProduct finds a product by the first of the barcodes that matches, with its price in the store; the
// barcode found is returned too (it tells a weighed barcode from a piece one).
func (s *Storage) MarkdownProduct(ctx context.Context, store string, barcodes []string, tz string) (models.MarkdownProduct, string, error) {
	var v models.MarkdownProduct
	var found string
	err := s.db.QueryRowContext(ctx, `SELECT p.id::text,p.code,p.name,p.is_weight,p.marking_type NOT IN ('','БезОсобенностейУчета'),b.barcode,
 (SELECT (price::numeric(30,2))::text FROM prices WHERE price_type=s.price_type AND product_id=p.id AND period<=(CURRENT_TIMESTAMP AT TIME ZONE $3) ORDER BY period DESC,doc_id DESC LIMIT 1)
 FROM product_barcodes b JOIN products p ON p.id=b.product_id JOIN stores s ON s.id=$1::uuid
 WHERE b.barcode=ANY($2::text[]) ORDER BY array_position($2::text[],b.barcode),b.is_base DESC,b.position LIMIT 1`, store, pq.Array(barcodes), tz).Scan(&v.ID, &v.Code, &v.Name, &v.IsWeight, &v.Marked, &found, &v.Price)
	v.Barcode = found
	return v, found, personnelError(err)
}

// AddMarkdown sends a batch for approval; an active position of the same batch in the store is a conflict. A marked
// product (Честный ЗНАК) comes with a marking code per unit, another one with none (invalid otherwise); a code already
// in an active request is a conflict. The reason is one the stores choose for the kind; «Другое» needs a comment.
func (s *Storage) AddMarkdown(ctx context.Context, in models.MarkdownInput, user int64, tz string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var marked bool
	if err = tx.QueryRowContext(ctx, "SELECT marking_type NOT IN ('','БезОсобенностейУчета') FROM products WHERE id=$1::uuid", in.ProductID).Scan(&marked); err != nil {
		return 0, personnelError(err)
	}
	if marked != (len(in.Marks) > 0) || (marked && float64(len(in.Marks)) != in.Quantity) {
		return 0, storage.ErrInvalid
	}
	if marked {
		var taken bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM markdown_marks k JOIN markdowns m ON m.id=k.markdown_id
 WHERE k.mark=ANY($1::text[]) AND m.status IN ('pending','approved'))`, pq.Array(in.Marks)).Scan(&taken); err != nil {
			return 0, err
		}
		if taken {
			return 0, storage.ErrConflict
		}
	}
	if in.ReasonID != nil {
		var other bool
		err = tx.QueryRowContext(ctx, "SELECT other FROM request_reasons WHERE id=$1 AND kind=COALESCE(NULLIF($2,''),'markdown') AND enabled FOR KEY SHARE", *in.ReasonID, in.Kind).Scan(&other)
		if errors.Is(err, sql.ErrNoRows) || err == nil && other && in.Comment == "" {
			return 0, storage.ErrInvalid
		}
		if err != nil {
			return 0, err
		}
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO markdowns(store_id,product_id,quantity,produced,expires,shelf_life,comment,created_by,created_at,status_by,status_at,kind,reason_id)
 VALUES($1::uuid,$2::uuid,$3,$4::date,$5::date,$6,$7,$8,`+markdownNow("$9")+`,$8,`+markdownNow("$9")+`,COALESCE(NULLIF($10,''),'markdown'),$11) RETURNING id`,
		in.StoreID, in.ProductID, in.Quantity, in.Produced, in.Expires, in.ShelfLife, in.Comment, user, tz, in.Kind, in.ReasonID).Scan(&id)
	if err != nil {
		return 0, personnelError(err)
	}
	if len(in.Marks) > 0 {
		if _, err = tx.ExecContext(ctx, "INSERT INTO markdown_marks(markdown_id,mark) SELECT $1,unnest($2::text[])", id, pq.Array(in.Marks)); err != nil {
			return 0, personnelError(err)
		}
	}
	if err = markdownHistory(ctx, tx, id, "pending", user, tz); err != nil {
		return 0, err
	}
	return id, personnelError(tx.Commit())
}

func markdownHistory(ctx context.Context, tx *sql.Tx, id int64, status string, user int64, tz string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO markdown_history(markdown_id,status,user_id,at) VALUES($1,$2,$3,"+markdownNow("$4")+")", id, status, user, tz)
	return personnelError(err)
}

// changeMarkdown changes the status of a position when its status is one of from; a position in another
// status is a conflict.
func (s *Storage) changeMarkdown(ctx context.Context, id int64, from []string, set string, args []any, status string, user int64, tz string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current string
	if err = tx.QueryRowContext(ctx, "SELECT status FROM markdowns WHERE id=$1 FOR UPDATE", id).Scan(&current); err != nil {
		return personnelError(err)
	}
	allowed := false
	for _, v := range from {
		allowed = allowed || v == current
	}
	if !allowed {
		return storage.ErrConflict
	}
	params := append([]any{id, status, user, tz}, args...)
	if _, err = tx.ExecContext(ctx, "UPDATE markdowns SET status=$2,status_by=$3,status_at="+markdownNow("$4")+set+" WHERE id=$1", params...); err != nil {
		return personnelError(err)
	}
	if err = markdownHistory(ctx, tx, id, status, user, tz); err != nil {
		return err
	}
	return personnelError(tx.Commit())
}

// FinishMarkdown is set by the store on a pending or approved position (sold out or no longer needed).
func (s *Storage) FinishMarkdown(ctx context.Context, id int64, user int64, tz string) error {
	return s.changeMarkdown(ctx, id, []string{"pending", "approved"}, "", nil, "done", user, tz)
}

// WithdrawMarkdown is set by the store on a request still waiting for approval: it is withdrawn (cancelled), nobody
// decides it; a request in another status is a conflict.
func (s *Storage) WithdrawMarkdown(ctx context.Context, id int64, user int64, tz string) error {
	return s.changeMarkdown(ctx, id, []string{"pending"}, "", nil, "cancelled", user, tz)
}

// ApproveDueMarkdowns approves the markdowns pending for at least after with the discount (the returns and the
// write-offs wait for the office, so do the markdowns whose approval the office cancelled and those the rules left to
// it); the change is made by nobody (status_by is empty). It returns how many were approved. Used while the rules of the
// approval are off.
func (s *Storage) ApproveDueMarkdowns(ctx context.Context, after time.Duration, discount int, tz string) (int64, error) {
	now := markdownNow("$1")
	res, err := s.db.ExecContext(ctx, `WITH due AS (UPDATE markdowns SET status='approved',discount=$2,status_by=NULL,status_at=`+now+`
 WHERE status='pending' AND kind='markdown' AND NOT manual AND judged_at IS NULL AND status_at <= `+now+` - make_interval(secs => $3) RETURNING id)
 INSERT INTO markdown_history(markdown_id,status,user_id,at) SELECT id,'approved',NULL,`+now+` FROM due`, tz, discount, after.Seconds())
	if err != nil {
		return 0, personnelError(err)
	}
	return res.RowsAffected()
}

// MarkdownPending tells whether photos may be added to the position: it is pending.
func (s *Storage) MarkdownPending(ctx context.Context, id int64) error {
	var status string
	if err := s.db.QueryRowContext(ctx, "SELECT status FROM markdowns WHERE id=$1", id).Scan(&status); err != nil {
		return personnelError(err)
	}
	if status != "pending" {
		return storage.ErrConflict
	}
	return nil
}

// AddMarkdownPhoto records a photo stored in S3; the position must still be pending.
func (s *Storage) AddMarkdownPhoto(ctx context.Context, p models.MarkdownPhoto, user int64, tz string) error {
	res, err := s.db.ExecContext(ctx, `INSERT INTO markdown_photos(id,markdown_id,s3_key,content_type,size,created_by,created_at)
 SELECT $1::uuid,m.id,$3,$4,$5,$6,`+markdownNow("$7")+` FROM markdowns m WHERE m.id=$2 AND m.status='pending'`, p.ID, p.MarkdownID, p.Key, p.ContentType, p.Size, user, tz)
	if err != nil {
		return personnelError(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	return s.MarkdownPending(ctx, p.MarkdownID)
}

func (s *Storage) MarkdownPhoto(ctx context.Context, id string) (models.MarkdownPhoto, error) {
	var v models.MarkdownPhoto
	err := s.db.QueryRowContext(ctx, "SELECT id::text,markdown_id,s3_key,content_type,size FROM markdown_photos WHERE id=$1::uuid", id).Scan(&v.ID, &v.MarkdownID, &v.Key, &v.ContentType, &v.Size)
	return v, personnelError(err)
}

// GoodsRequests lists the requests of the stores for «АРМ товароведа»: the pending and approved ones and those changed
// in the last days, the newest first.
func (s *Storage) GoodsRequests(ctx context.Context, days int, tz string) ([]models.Markdown, error) {
	return s.markdownList(ctx, "SELECT "+markdownColumns+markdownFrom+` WHERE m.status IN ('pending','approved')
 OR m.status_at >= `+markdownNow("$1")+` - make_interval(days => $2) ORDER BY m.created_at DESC,m.id DESC`, tz, days)
}

func (s *Storage) markdownList(ctx context.Context, query string, args ...any) ([]models.Markdown, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Markdown{}
	for rows.Next() {
		v, err := scanMarkdown(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// DecideGoodsRequest approves (with the discount of a markdown) or rejects a pending request with the message to the
// store; a request in another status is a conflict.
func (s *Storage) DecideGoodsRequest(ctx context.Context, id int64, approve bool, discount *int, message string, user int64, tz string) error {
	status := "rejected"
	if approve {
		status = "approved"
	}
	return s.changeMarkdown(ctx, id, []string{"pending"}, ",discount=$5,decision=$6", []any{discount, message}, status, user, tz)
}

// RevokeGoodsRequest cancels the approval of a request (automatic or not): it is pending again without the discount,
// the message and the check, and waits for the office (no automatic approval). A request not approved is a conflict.
func (s *Storage) RevokeGoodsRequest(ctx context.Context, id, user int64, tz string) error {
	return s.changeMarkdown(ctx, id, []string{"approved"}, ",discount=NULL,decision='',checked_by=NULL,checked_at=NULL,manual=true,rule_id=NULL,review=NULL", nil, "pending", user, tz)
}

// HoldGoodsRequest stops the automatic approval of a pending request: it waits for the office. Another request (decided
// or stopped already) is a conflict.
func (s *Storage) HoldGoodsRequest(ctx context.Context, id, user int64, tz string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var open bool
	if err = tx.QueryRowContext(ctx, "SELECT status='pending' AND NOT manual FROM markdowns WHERE id=$1 FOR UPDATE", id).Scan(&open); err != nil {
		return personnelError(err)
	}
	if !open {
		return storage.ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "UPDATE markdowns SET manual=true WHERE id=$1", id); err != nil {
		return personnelError(err)
	}
	if err = markdownHistory(ctx, tx, id, "held", user, tz); err != nil {
		return err
	}
	return personnelError(tx.Commit())
}

// SearchGoodsRequests finds the requests by the number of the request (id, 0 — none) or a part of the number of the
// document (document: lower case, without hyphens; empty — none), however old they are, with the other requests of the
// same documents.
func (s *Storage) SearchGoodsRequests(ctx context.Context, id int64, document string, limit int, tz string) ([]models.Markdown, error) {
	return s.markdownList(ctx, `WITH hit AS (SELECT m.store_id,m.id,m.return_request_id,m.document FROM markdowns m LEFT JOIN return_request rr ON rr.id=m.return_request_id
 WHERE m.id=$2 OR ($3<>'' AND strpos(lower(replace(CASE WHEN m.return_request_id IS NULL THEN m.document ELSE COALESCE(rr.number,'') END,'-','')),$3)>0)
 ORDER BY m.id DESC LIMIT $4) SELECT `+markdownColumns+markdownFrom+` WHERE m.id IN (SELECT id FROM hit)
 OR m.return_request_id IN (SELECT return_request_id FROM hit WHERE return_request_id IS NOT NULL)
 OR (m.kind='writeoff' AND m.document<>'' AND (m.store_id,m.document) IN (SELECT store_id,document FROM hit)) ORDER BY m.created_at DESC,m.id DESC`, tz, id, document, limit)
}

// CheckGoodsRequest marks a request approved automatically as checked by the office; another one is a conflict.
func (s *Storage) CheckGoodsRequest(ctx context.Context, id, user int64, tz string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE markdowns SET checked_by=$2,checked_at=`+markdownNow("$3")+`
 WHERE id=$1 AND status='approved' AND status_by IS NULL AND checked_at IS NULL`, id, user, tz)
	if err != nil {
		return personnelError(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	var exists bool
	if err = s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM markdowns WHERE id=$1)", id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return storage.ErrNotFound
	}
	return storage.ErrConflict
}

// lockApproved locks the requests sent by the store: each of them is an approved request of the kind of the store (a
// conflict otherwise, the request was decided or sent again meanwhile).
func lockApproved(ctx context.Context, tx *sql.Tx, store, kind string, ids []int64) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT id FROM markdowns WHERE id=ANY($1::bigint[]) AND store_id=$2::uuid AND kind=$3
 AND status='approved' FOR UPDATE) l`, pq.Array(ids), store, kind).Scan(&n); err != nil {
		return personnelError(err)
	}
	if n != len(ids) {
		return storage.ErrConflict
	}
	return nil
}

// sendApproved marks the approved requests sent (done) with the return request or the document and writes the history.
func sendApproved(ctx context.Context, tx *sql.Tx, ids []int64, returnRequest any, document string, user int64, tz string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE markdowns SET status='done',status_by=$2,status_at=`+markdownNow("$3")+`,return_request_id=$4::uuid,document=$5
 WHERE id=ANY($1::bigint[])`, pq.Array(ids), user, tz, returnRequest, document); err != nil {
		return personnelError(err)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO markdown_history(markdown_id,status,user_id,at) SELECT unnest($1::bigint[]),'done',$2,`+markdownNow("$3"), pq.Array(ids), user, tz)
	return personnelError(err)
}

// SendMarkdownReturns sends the approved returns of a store to 1C: the return request r with the message of the queue
// that sends it, the returns marked sent with it, in one transaction.
func (s *Storage) SendMarkdownReturns(ctx context.Context, store string, ids []int64, r models.ReturnRequest, message models.Message, user int64, tz string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockApproved(ctx, tx, store, models.RequestReturn, ids); err != nil {
		return err
	}
	if _, err = addMessage(ctx, tx, message); err != nil {
		return err
	}
	if err = (returnTx{tx}).ValidateReturn(ctx, r); err != nil {
		return err
	}
	if err = (returnTx{tx}).SaveReturn(ctx, r, true); err != nil {
		return err
	}
	if err = sendApproved(ctx, tx, ids, r.ID.String(), "", user, tz); err != nil {
		return err
	}
	return tx.Commit()
}

// WriteOffMarkdowns writes off the approved write-offs of a store with the document entered by the store.
func (s *Storage) WriteOffMarkdowns(ctx context.Context, store string, ids []int64, document string, user int64, tz string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockApproved(ctx, tx, store, models.RequestWriteOff, ids); err != nil {
		return err
	}
	if err = sendApproved(ctx, tx, ids, nil, document, user, tz); err != nil {
		return err
	}
	return personnelError(tx.Commit())
}

// SetMarkdownDocument changes the document of a write-off written off; another request is a conflict.
func (s *Storage) SetMarkdownDocument(ctx context.Context, id int64, document string) error {
	res, err := s.db.ExecContext(ctx, "UPDATE markdowns SET document=$2 WHERE id=$1 AND kind='writeoff' AND status='done' AND return_request_id IS NULL", id, document)
	if err != nil {
		return personnelError(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	var exists bool
	if err = s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM markdowns WHERE id=$1)", id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return storage.ErrNotFound
	}
	return storage.ErrConflict
}
