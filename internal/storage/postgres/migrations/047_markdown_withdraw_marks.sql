-- A store withdraws its request still waiting for approval (cancelled): the office does not decide it, RMS does not
-- approve it automatically, the batch may be sent again.
ALTER TABLE markdowns DROP CONSTRAINT markdowns_status_check;
ALTER TABLE markdowns ADD CONSTRAINT markdowns_status_check CHECK (status IN ('pending','approved','rejected','done','cancelled'));
ALTER TABLE markdown_history DROP CONSTRAINT markdown_history_status_check;
ALTER TABLE markdown_history ADD CONSTRAINT markdown_history_status_check CHECK (status IN ('pending','approved','rejected','done','cancelled'));

-- A batch is a product with its production date and its expiry date: the same product with another of the dates is
-- another batch (one active request of a kind per batch in a store).
DROP INDEX idx_markdowns_batch;
CREATE UNIQUE INDEX idx_markdowns_batch ON markdowns (store_id, product_id, produced, expires, kind) WHERE status IN ('pending','approved');

-- The marking codes (Честный ЗНАК) of a marked product: one per unit, scanned by the store with the request.
CREATE TABLE markdown_marks (
 markdown_id BIGINT NOT NULL REFERENCES markdowns(id) ON DELETE CASCADE,
 mark TEXT NOT NULL CHECK (char_length(mark) BETWEEN 1 AND 300),
 PRIMARY KEY (markdown_id, mark)
);
CREATE INDEX idx_markdown_marks_mark ON markdown_marks (mark);
