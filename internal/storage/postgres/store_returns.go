package postgres

import (
	"context"

	"github.com/lib/pq"
	"rms/internal/domain/models"
)

// The return requests of the stores for «АРМ товароведа»: the header with the store, who saved it, the seller (the
// last name seen of the badge), the sizes with the product of the first line, and the last message of the queue sending it to 1C. $1 — the time zone of
// the stores.
const storeReturnColumns = `r.id::text,to_char(r.date AT TIME ZONE $1,'YYYY-MM-DD"T"HH24:MI:SS'),COALESCE(r.number,''),r.status,
 r.store_id::text,s.code,s.name,COALESCE(u.name,''),
 COALESCE((SELECT e.seller_name FROM seller_events e WHERE e.seller_id=r.seller::text ORDER BY e.at DESC,e.id DESC LIMIT 1),''),
 (SELECT count(DISTINCT i.line) FROM return_request_items i WHERE i.return_request_id=r.id),
 (SELECT COALESCE(sum(i.amount),0)::float8 FROM return_request_items i WHERE i.return_request_id=r.id),
 (SELECT count(*) FROM return_request_items i WHERE i.return_request_id=r.id AND i.mark IS NOT NULL),
 COALESCE((SELECT p.name FROM return_request_items i JOIN products p ON p.id=i.product_id WHERE i.return_request_id=r.id ORDER BY i.line LIMIT 1),''),
 COALESCE(q.status,-1),COALESCE(q.attempts,0),COALESCE(q.max_attempts,0),COALESCE(q.error_message,''),
 COALESCE(to_char(q.created_at AT TIME ZONE $1,'YYYY-MM-DD"T"HH24:MI:SS'),'')`
const storeReturnFrom = ` FROM return_request r JOIN stores s ON s.id=r.store_id LEFT JOIN users u ON u.id=r.manager
 LEFT JOIN LATERAL (SELECT status,attempts,max_attempts,error_message,created_at FROM message_queue
  WHERE task_handler='return_request' AND payload->>'id'=r.id::text ORDER BY id DESC LIMIT 1) q ON true`

// The states of a message of the queue by its status (models.Message*).
var queueStates = map[int]string{0: "pending", 1: "processing", 2: "done", 3: "failed"}

func scanStoreReturn(row interface{ Scan(...any) error }) (models.StoreReturn, error) {
	var v models.StoreReturn
	var queue int
	err := row.Scan(&v.ID, &v.Date, &v.Number, &v.Status, &v.StoreID, &v.StoreCode, &v.StoreName, &v.Manager, &v.Seller,
		&v.Lines, &v.Units, &v.Marks, &v.Product, &queue, &v.Attempts, &v.MaxAttempts, &v.Error, &v.QueuedAt)
	v.Queue = queueStates[queue]
	return v, err
}

// StoreReturns lists the return requests of all the stores: the active ones (not cancelled or completed) and those of
// the last days, the newest first; those sent from the approved returns are among the requests (markdowns).
func (s *Storage) StoreReturns(ctx context.Context, days int, tz string) ([]models.StoreReturn, error) {
	return s.storeReturnList(ctx, "SELECT "+storeReturnColumns+storeReturnFrom+`
 WHERE (r.status NOT IN ('CANCELLED','COMPLETED') OR r.date >= CURRENT_TIMESTAMP - make_interval(days => $2))
 AND NOT EXISTS(SELECT 1 FROM markdowns m WHERE m.return_request_id=r.id)
 ORDER BY r.date DESC,r.id`, tz, days)
}

// SearchStoreReturns finds the returns made without a request by a part of their number of 1C (lower case, without
// hyphens), however old they are.
func (s *Storage) SearchStoreReturns(ctx context.Context, number string, limit int, tz string) ([]models.StoreReturn, error) {
	return s.storeReturnList(ctx, "SELECT "+storeReturnColumns+storeReturnFrom+`
 WHERE strpos(lower(replace(COALESCE(r.number,''),'-','')),$2)>0 AND NOT EXISTS(SELECT 1 FROM markdowns m WHERE m.return_request_id=r.id)
 ORDER BY r.date DESC,r.id LIMIT $3`, tz, number, limit)
}

func (s *Storage) storeReturnList(ctx context.Context, query string, args ...any) ([]models.StoreReturn, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.StoreReturn{}
	for rows.Next() {
		v, err := scanStoreReturn(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// StoreReturn gives a return request with its lines: the products, the quantities and the marking codes.
func (s *Storage) StoreReturn(ctx context.Context, id string, tz string) (models.StoreReturn, error) {
	v, err := scanStoreReturn(s.db.QueryRowContext(ctx, "SELECT "+storeReturnColumns+storeReturnFrom+" WHERE r.id=$2::uuid", tz, id))
	if err != nil {
		return v, personnelError(err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT i.line,i.product_id::text,COALESCE(p.code,''),COALESCE(p.name,''),sum(i.amount)::float8,
 COALESCE(array_agg(i.mark ORDER BY i.mark) FILTER (WHERE i.mark IS NOT NULL),'{}')
 FROM return_request_items i LEFT JOIN products p ON p.id=i.product_id WHERE i.return_request_id=$1::uuid
 GROUP BY i.line,i.product_id,p.code,p.name ORDER BY i.line`, id)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	v.Items = []models.StoreReturnLine{}
	for rows.Next() {
		var line models.StoreReturnLine
		var marks pq.StringArray
		if err := rows.Scan(&line.Line, &line.ProductID, &line.Code, &line.Name, &line.Amount, &marks); err != nil {
			return v, err
		}
		line.Marks = []string(marks)
		v.Items = append(v.Items, line)
	}
	return v, rows.Err()
}
