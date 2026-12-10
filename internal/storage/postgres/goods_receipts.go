package postgres

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"rms/internal/domain/models"
)

// ReceiptStoreIDs is the open stores (not closed in 1C, not archived in the directory) whose receipts RMS polls.
func (s *Storage) ReceiptStoreIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.id::text FROM stores s WHERE NOT `+closedStore("s")+` AND s.status<>'arch' ORDER BY s.code,s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// receiptKeepDays: the accepted receipts are kept this long (the monitoring shows a day, the day before at most).
const receiptKeepDays = 60

var receiptMoment = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})(?:[T ](\d{2}:\d{2}(?::\d{2})?))?`)

// receiptTime is the date of a document of 1C as a timestamp ("" — none or not a date).
func receiptTime(v string) string {
	m := receiptMoment.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return ""
	}
	if m[2] == "" {
		return m[1] + " 00:00:00"
	}
	return m[1] + " " + m[2]
}

// SaveGoodsReceipts keeps the receipts of a store as 1C has them now (now — the time of the stores). A receipt seen
// shipped or accepted for the first time takes the time; one first seen already accepted — the date of its document.
// A shipped receipt that left the list of the store is accepted (the list of the store has what is still to accept); a
// receipt that left it before it was shipped is forgotten. The accepted receipts older than receiptKeepDays go.
func (s *Storage) SaveGoodsReceipts(ctx context.Context, store string, items []models.GoodsReceipt, now time.Time) error {
	type row struct {
		Type      string  `json:"type"`
		ID        string  `json:"id"`
		Number    string  `json:"number"`
		Status    string  `json:"status"`
		Sender    string  `json:"sender"`
		Amount    float64 `json:"amount"`
		CreatedAt string  `json:"created_at"`
	}
	seen := map[[2]string]bool{}
	rows := []row{}
	for _, v := range items {
		key := [2]string{v.Type, v.ID}
		if seen[key] {
			continue
		}
		seen[key] = true
		rows = append(rows, row{Type: v.Type, ID: v.ID, Number: v.Number, Status: strings.ToUpper(strings.TrimSpace(v.Status)), Sender: v.Sender, Amount: v.Amount, CreatedAt: receiptTime(v.CreatedAt)})
	}
	data, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	at := now.Format("2006-01-02 15:04:05")
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO goods_receipts(type,id,store_id,number,status,sender,amount,created_at,shipped_at,accepted_at,seen_at)
 SELECT left(r.type,40),r.id,$1::uuid,left(r.number,64),left(r.status,40),left(r.sender,200),r.amount,NULLIF(r.created_at,'')::timestamp,
  CASE WHEN r.status='SHIPPED' THEN $3::timestamp WHEN r.status='ACCEPTED' THEN COALESCE(NULLIF(r.created_at,'')::timestamp,$3::timestamp) END,
  CASE WHEN r.status='ACCEPTED' THEN COALESCE(NULLIF(r.created_at,'')::timestamp,$3::timestamp) END,
  $3::timestamp
 FROM jsonb_to_recordset($2::jsonb) AS r(type text,id text,number text,status text,sender text,amount numeric,created_at text)
 ON CONFLICT (type,id) DO UPDATE SET store_id=EXCLUDED.store_id,number=EXCLUDED.number,status=EXCLUDED.status,sender=EXCLUDED.sender,
  amount=EXCLUDED.amount,created_at=EXCLUDED.created_at,seen_at=EXCLUDED.seen_at,
  shipped_at=COALESCE(goods_receipts.shipped_at,CASE WHEN EXCLUDED.status IN ('SHIPPED','ACCEPTED') THEN $3::timestamp END),
  accepted_at=COALESCE(goods_receipts.accepted_at,CASE WHEN EXCLUDED.status='ACCEPTED' THEN $3::timestamp END)`, store, string(data), at); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE goods_receipts SET accepted_at=$2::timestamp
 WHERE store_id=$1::uuid AND seen_at<$2::timestamp AND accepted_at IS NULL AND shipped_at IS NOT NULL`, store, at); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM goods_receipts WHERE store_id=$1::uuid AND
 (seen_at<$2::timestamp AND shipped_at IS NULL OR accepted_at<$2::timestamp-make_interval(days=>$3))`, store, at, receiptKeepDays); err != nil {
		return err
	}
	return tx.Commit()
}
