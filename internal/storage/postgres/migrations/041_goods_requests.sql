-- The requests of the stores for approval in «АРМ товароведа» (merchandiser): markdowns, returns and write-offs. They
-- live in markdowns (the same batch of a product in a store with its photos and history): kind tells them apart,
-- reason is the reason the store gives. The office approves (a markdown — with a discount) or rejects a request;
-- decision is its message to the store. A markdown nobody decided is still approved automatically (status_by empty);
-- checked_by/checked_at mark such a markdown checked by the office. Only markdowns are approved automatically.
ALTER TABLE markdowns ADD COLUMN kind TEXT NOT NULL DEFAULT 'markdown' CHECK (kind IN ('markdown','return','writeoff'));
ALTER TABLE markdowns ADD COLUMN reason TEXT NOT NULL DEFAULT '' CHECK (char_length(reason) <= 200);
ALTER TABLE markdowns ADD COLUMN decision TEXT NOT NULL DEFAULT '' CHECK (char_length(decision) <= 1000);
ALTER TABLE markdowns ADD COLUMN checked_by BIGINT REFERENCES users(id) ON DELETE RESTRICT;
ALTER TABLE markdowns ADD COLUMN checked_at TIMESTAMP;

ALTER TABLE markdowns DROP CONSTRAINT markdowns_status_check;
ALTER TABLE markdowns ADD CONSTRAINT markdowns_status_check CHECK (status IN ('pending','approved','rejected','done'));
ALTER TABLE markdown_history DROP CONSTRAINT markdown_history_status_check;
ALTER TABLE markdown_history ADD CONSTRAINT markdown_history_status_check CHECK (status IN ('pending','approved','rejected','done'));
-- A discount is for an approved markdown only (kept after it is finished); a return or a write-off has none.
ALTER TABLE markdowns DROP CONSTRAINT markdowns_check2;
ALTER TABLE markdowns ADD CONSTRAINT markdowns_approved_discount CHECK (kind <> 'markdown' OR status <> 'approved' OR discount IS NOT NULL);
ALTER TABLE markdowns ADD CONSTRAINT markdowns_kind_discount CHECK (kind = 'markdown' OR discount IS NULL);
ALTER TABLE markdowns ADD CONSTRAINT markdowns_rejected_discount CHECK (status <> 'rejected' OR discount IS NULL);

-- One active request of a kind per batch in a store; a rejected or finished one may be sent again.
DROP INDEX idx_markdowns_batch;
CREATE UNIQUE INDEX idx_markdowns_batch ON markdowns (store_id, product_id, produced, kind) WHERE status IN ('pending','approved');
CREATE INDEX idx_markdowns_requests ON markdowns (status, status_at, kind);

-- «АРМ товароведа» is an application of the roles.
ALTER TABLE role_apps DROP CONSTRAINT role_apps_app_check;
ALTER TABLE role_apps ADD CONSTRAINT role_apps_app_check CHECK (app IN ('store','stoppers','territory','equipment','sales-plans','merchandiser'));
