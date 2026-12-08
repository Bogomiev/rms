-- The activity of the sellers: the last action (a tap, typing, a scan) on a device of the store with the seller chosen,
-- by day, in the time of the stores; the site reports it at most every 5 minutes. «АРМ ТУ» shows it; at 23:30 the
-- sellers still in the stores are gone out at the time of their last activity (the seller_close job).
CREATE TABLE seller_activity (
 store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
 seller_id TEXT NOT NULL CHECK (char_length(seller_id) BETWEEN 1 AND 64),
 seller_name TEXT NOT NULL CHECK (char_length(seller_name) <= 200),
 day DATE NOT NULL,
 last_at TIMESTAMP NOT NULL,
 PRIMARY KEY (store_id, seller_id, day)
);
