-- The sellers of the stores: a seller scans the badge on the site of the store (the seller from 1C) — «in», presses
-- «Выйти» — «out». at is the time in the time zone of the stores. «АРМ ТУ» shows who came in and out today.
CREATE TABLE seller_events (
 id BIGSERIAL PRIMARY KEY,
 store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
 seller_id TEXT NOT NULL CHECK (char_length(seller_id) BETWEEN 1 AND 64),
 seller_name TEXT NOT NULL CHECK (char_length(seller_name) <= 200),
 user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
 kind TEXT NOT NULL CHECK (kind IN ('in','out')),
 at TIMESTAMP NOT NULL
);
CREATE INDEX idx_seller_events_store_at ON seller_events (store_id, at);

-- The favourite stores of a user («Мои магазины» of «АРМ ТУ»): the same list on any device.
CREATE TABLE user_favorite_stores (
 user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 PRIMARY KEY (user_id, store_id)
);
