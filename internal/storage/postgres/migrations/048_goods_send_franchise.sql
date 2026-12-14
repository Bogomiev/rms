-- The store sends its approved returns to 1C and writes off its approved write-offs. A return sent goes to 1C as a
-- return request (return_request_id; the number of the document comes from 1C into return_request.number); the
-- document of a write-off (document) is entered by the store.
ALTER TABLE markdowns ADD COLUMN return_request_id UUID REFERENCES return_request(id) ON DELETE SET NULL;
ALTER TABLE markdowns ADD COLUMN document TEXT NOT NULL DEFAULT '' CHECK (char_length(document) <= 100);
CREATE INDEX idx_markdowns_return_request ON markdowns (return_request_id) WHERE return_request_id IS NOT NULL;

-- «АРМ УФ» (the manager of a franchise) sees the stores of the owner given to the user.
ALTER TABLE users ADD COLUMN owner_id BIGINT REFERENCES store_owners(id) ON DELETE SET NULL;
ALTER TABLE role_apps DROP CONSTRAINT role_apps_app_check;
ALTER TABLE role_apps ADD CONSTRAINT role_apps_app_check CHECK (app IN ('store','stoppers','territory','equipment','sales-plans','merchandiser','pricing','franchise'));
