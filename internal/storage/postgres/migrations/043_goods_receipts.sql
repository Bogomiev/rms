-- The receipts of goods of the stores (приёмки) as RMS sees them in 1C (GetGoodsReceipts, polled store by store): the
-- task «Приёмка» of a day in «АРМ ТУ». A receipt is a document of 1C (its type and id) shipped to a store; the store
-- accepts it on its site. shipped_at — when RMS first saw it shipped (or accepted), accepted_at — when RMS first saw it
-- accepted or saw it leave the list of the store; for a receipt first seen accepted both are the date of the document.
-- Times are of the stores (the scheduler time zone).
CREATE TABLE goods_receipts (
 type TEXT NOT NULL CHECK (btrim(type) <> '' AND char_length(type) <= 40),
 id TEXT NOT NULL CHECK (btrim(id) <> '' AND char_length(id) <= 128),
 store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
 number TEXT NOT NULL DEFAULT '' CHECK (char_length(number) <= 64),
 status TEXT NOT NULL DEFAULT '' CHECK (char_length(status) <= 40),
 sender TEXT NOT NULL DEFAULT '' CHECK (char_length(sender) <= 200),
 amount NUMERIC(14,2) NOT NULL DEFAULT 0,
 created_at TIMESTAMP,
 shipped_at TIMESTAMP,
 accepted_at TIMESTAMP,
 seen_at TIMESTAMP NOT NULL,
 PRIMARY KEY (type, id)
);
CREATE INDEX idx_goods_receipts_store ON goods_receipts (store_id, shipped_at);
CREATE INDEX idx_goods_receipts_open ON goods_receipts (shipped_at) WHERE accepted_at IS NULL;
