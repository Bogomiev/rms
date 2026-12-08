-- The stores directory of the administration: 1C brings a store (code, name, address, price types); the administration
-- adds what 1C does not know. The owners of the stores: the own network or a franchisee (franchise).
CREATE TABLE store_owners (
 id BIGSERIAL PRIMARY KEY,
 name TEXT NOT NULL UNIQUE CHECK (char_length(btrim(name)) BETWEEN 1 AND 200),
 legal_entity TEXT NOT NULL DEFAULT '' CHECK (char_length(legal_entity) <= 500),
 franchise BOOLEAN NOT NULL DEFAULT FALSE,
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- status: opening (status_date — the planned opening), on, arch (status_date — the closing); format: dobro «Доброфлот»,
-- ikor «Икорный»; tu_user_id — the territorial manager; hours — 7 days from Monday: ["10:00","22:00"] or null (a day off),
-- null — not set. 1C updates only its own columns, these stay.
ALTER TABLE stores
 ADD COLUMN status TEXT NOT NULL DEFAULT 'on' CHECK (status IN ('opening','on','arch')),
 ADD COLUMN status_date DATE,
 ADD COLUMN format TEXT NOT NULL DEFAULT '' CHECK (format IN ('','dobro','ikor')),
 ADD COLUMN region TEXT NOT NULL DEFAULT '' CHECK (char_length(region) <= 100),
 ADD COLUMN tu_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
 ADD COLUMN owner_id BIGINT REFERENCES store_owners(id) ON DELETE RESTRICT,
 ADD COLUMN hours JSONB CHECK (hours IS NULL OR jsonb_typeof(hours) = 'array' AND jsonb_array_length(hours) = 7);

-- The stores closed in 1C (the name starts with «ЯЯЯ») are archived.
UPDATE stores SET status = 'arch' WHERE name ~ '^\s*[Яя]{3}';

-- The special days of a store: they override the usual hours on the date (a holiday, a stocktaking, a short day).
CREATE TABLE store_special_days (
 store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
 day DATE NOT NULL,
 is_open BOOLEAN NOT NULL,
 opens TIME,
 closes TIME,
 reason TEXT NOT NULL DEFAULT '' CHECK (char_length(reason) <= 200),
 PRIMARY KEY (store_id, day),
 CHECK (NOT is_open OR opens IS NOT NULL AND closes IS NOT NULL AND opens < closes)
);
