-- Markdowns (уценка): a store sends a batch of a product for markdown. A position is a batch — a product and its
-- production date in a store. Statuses: pending → approved → done. Nobody answers by hand: a position is approved
-- automatically 20 minutes after it is sent, with a fixed discount (the cashier applies it; prices and tags do not
-- change). The store finishes a position (sold out or written off), a pending one too. status_by is empty when the
-- change was made automatically. status_at is the time of the last change (the store list shows finished
-- positions only on the day of the change); every change is kept in markdown_history.

CREATE TABLE markdowns (
 id BIGSERIAL PRIMARY KEY,
 store_id UUID NOT NULL REFERENCES stores(id) ON DELETE RESTRICT,
 product_id UUID NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
 quantity NUMERIC(12,3) NOT NULL CHECK (quantity > 0 AND quantity <= 99999),
 produced DATE NOT NULL,
 expires DATE NOT NULL,
 shelf_life TEXT NOT NULL DEFAULT '' CHECK (char_length(shelf_life) <= 20),
 comment TEXT NOT NULL DEFAULT '' CHECK (char_length(comment) <= 1000),
 status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','done')),
 -- discount: set on approval and kept after the store finishes the position.
 discount SMALLINT CHECK (discount BETWEEN 1 AND 99),
 created_by BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
 created_at TIMESTAMP NOT NULL,
 status_by BIGINT REFERENCES users(id) ON DELETE RESTRICT,
 status_at TIMESTAMP NOT NULL,
 CHECK (expires > produced),
 CHECK (status <> 'pending' OR discount IS NULL),
 CHECK (status <> 'approved' OR discount IS NOT NULL)
);
-- One active position per batch in a store; a finished batch may be sent again.
CREATE UNIQUE INDEX idx_markdowns_batch ON markdowns (store_id, product_id, produced) WHERE status IN ('pending','approved');
CREATE INDEX idx_markdowns_store ON markdowns (store_id, status);
CREATE INDEX idx_markdowns_status ON markdowns (status, status_at);

-- Photos of a position (S3 objects under markdowns/); added while the position is pending, never removed.
CREATE TABLE markdown_photos (
 id UUID PRIMARY KEY,
 markdown_id BIGINT NOT NULL REFERENCES markdowns(id) ON DELETE CASCADE,
 s3_key TEXT NOT NULL UNIQUE,
 content_type TEXT NOT NULL CHECK (content_type IN ('image/jpeg','image/png','image/webp')),
 size INT NOT NULL CHECK (size > 0),
 created_by BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
 created_at TIMESTAMP NOT NULL
);
CREATE INDEX idx_markdown_photos_markdown ON markdown_photos (markdown_id, created_at);

CREATE TABLE markdown_history (
 id BIGSERIAL PRIMARY KEY,
 markdown_id BIGINT NOT NULL REFERENCES markdowns(id) ON DELETE CASCADE,
 status TEXT NOT NULL CHECK (status IN ('pending','approved','done')),
 user_id BIGINT REFERENCES users(id) ON DELETE RESTRICT,
 at TIMESTAMP NOT NULL
);
CREATE INDEX idx_markdown_history_markdown ON markdown_history (markdown_id, at);
