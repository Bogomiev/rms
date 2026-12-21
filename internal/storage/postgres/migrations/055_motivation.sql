-- «Планы продаж» → «Мотивационные акции»: a bonus to the sellers for the sales of some products. An action has its
-- period, its stores (all, a list or groups with a pay of their own), its products with the pay (rubles per piece or
-- per kilogram, a percent of the sum), the widget on the screen of the seller and the results. A draft is not seen by
-- the stores; published_at publishes it, then its state goes by the dates.
CREATE TABLE motivation_actions (
 id BIGSERIAL PRIMARY KEY,
 name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
 date_from DATE NOT NULL,
 date_to DATE NOT NULL CHECK (date_to >= date_from),
 note TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
 -- {"all":true} | {"stores":[id…]} | {"groups":[{"id","name","stores":[id…]}…]}
 scope JSONB NOT NULL CHECK (jsonb_typeof(scope) = 'object'),
 -- [{"product_id","unit":"pc|kg|pct","pay":{"<group id or _>":number}}…]
 items JSONB NOT NULL CHECK (jsonb_typeof(items) = 'array'),
 widget JSONB NOT NULL CHECK (jsonb_typeof(widget) = 'object'),
 results JSONB NOT NULL CHECK (jsonb_typeof(results) = 'object'),
 published_at TIMESTAMP,
 published_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
 created_at TIMESTAMP NOT NULL DEFAULT NOW(),
 updated_at TIMESTAMP NOT NULL DEFAULT NOW(),
 updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL
);
CREATE INDEX idx_motivation_actions_to ON motivation_actions(date_to);

-- The files of the actions kept in the database (not in S3): the picture of the widget, the file of «Подробнее», the
-- ready files of the results. A file is uploaded before its action is saved (action_id NULL until then; such files
-- older than a day are removed); a file the action no longer refers to is removed when it is saved.
CREATE TABLE motivation_files (
 id UUID PRIMARY KEY,
 action_id BIGINT REFERENCES motivation_actions(id) ON DELETE CASCADE,
 name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
 type TEXT NOT NULL CHECK (type IN ('image/png','image/jpeg','image/webp','image/gif','application/pdf','text/html')),
 size INTEGER NOT NULL CHECK (size > 0),
 content BYTEA NOT NULL,
 created_at TIMESTAMP NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_motivation_files_action ON motivation_files(action_id);

-- «Мой результат» on the widget sums the lines of the receipts of a seller: the lines are found by their receipt.
CREATE INDEX IF NOT EXISTS idx_receipt_items_receipt ON receipt_items(receipt_id);
