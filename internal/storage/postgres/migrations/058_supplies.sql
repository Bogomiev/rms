-- «Хозснабжение»: the stationery and household goods the stores order from the central office (not products for sale: the
-- positions are not tied to the catalog). The office keeps the positions and the schedule of the groups of stores, a
-- store fills its request in «Сервис-деск», a picker of the warehouse gathers it.
CREATE TABLE supply_categories (
 id BIGSERIAL PRIMARY KEY,
 name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
 icon TEXT NOT NULL DEFAULT 'box' CHECK (icon IN ('pen','paper','spray','broom','roll','wear','box')),
 -- The order of the categories in the form, the card, the invoice and the picking.
 position INTEGER NOT NULL
);
CREATE UNIQUE INDEX idx_supply_categories_name ON supply_categories (lower(name));

CREATE TABLE supply_items (
 id BIGSERIAL PRIMARY KEY,
 category_id BIGINT NOT NULL REFERENCES supply_categories(id) ON DELETE RESTRICT,
 name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
 unit TEXT NOT NULL CHECK (char_length(unit) BETWEEN 1 AND 8),
 -- pack: the quantities are multiples of it; max_quantity: the limit of a request of a store, 0 — no limit.
 pack INTEGER NOT NULL DEFAULT 1 CHECK (pack BETWEEN 1 AND 100000),
 max_quantity INTEGER NOT NULL DEFAULT 0 CHECK (max_quantity = 0 OR max_quantity BETWEEN pack AND 1000000),
 note TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 120),
 -- rest_required: a store must tell its rest to order the position; active: the position is in the form of the stores.
 rest_required BOOLEAN NOT NULL DEFAULT FALSE,
 active BOOLEAN NOT NULL DEFAULT TRUE,
 -- kit: the quantity in the typical set of a new store, 0 — not in it.
 kit INTEGER NOT NULL DEFAULT 0 CHECK (kit BETWEEN 0 AND 1000000),
 -- The photo (a small square made by the site) is kept here, not in S3.
 photo BYTEA,
 photo_type TEXT NOT NULL DEFAULT '' CHECK (photo_type IN ('','image/jpeg','image/png','image/webp')),
 photo_at TIMESTAMP
);
CREATE UNIQUE INDEX idx_supply_items_name ON supply_items (lower(name));
CREATE INDEX idx_supply_items_category ON supply_items (category_id);

CREATE TABLE supply_groups (
 id BIGSERIAL PRIMARY KEY,
 name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
 -- weekly: the requests are taken every week on order_day (1 — Monday … 7 — Sunday) and delivered on delivery_day (0 —
 -- with the nearest delivery); otherwise once a month on the dates set by the office.
 weekly BOOLEAN NOT NULL DEFAULT FALSE,
 order_day SMALLINT NOT NULL DEFAULT 1 CHECK (order_day BETWEEN 1 AND 7),
 delivery_day SMALLINT NOT NULL DEFAULT 0 CHECK (delivery_day BETWEEN 0 AND 7),
 -- The days of the weekly schedule cancelled by the office.
 skipped DATE[] NOT NULL DEFAULT '{}'
);
CREATE UNIQUE INDEX idx_supply_groups_name ON supply_groups (lower(name));
ALTER TABLE stores ADD COLUMN supply_group_id BIGINT REFERENCES supply_groups(id) ON DELETE SET NULL;

-- A window of the schedule: the stores of the group fill their requests from date_from till date_to. nominal — the day of
-- the weekly schedule, it stays when the office moves the date (one window a week). deliver_by NULL — with the nearest
-- delivery.
CREATE TABLE supply_windows (
 id BIGSERIAL PRIMARY KEY,
 group_id BIGINT NOT NULL REFERENCES supply_groups(id) ON DELETE CASCADE,
 date_from DATE NOT NULL,
 date_to DATE NOT NULL CHECK (date_to >= date_from),
 deliver_by DATE CHECK (deliver_by > date_to),
 nominal DATE,
 UNIQUE (group_id, date_from)
);

-- A request of a store. Its number is its id (К-1001), 8 digits of it are in the QR of the invoice. A request of the
-- schedule takes its dates from the window; an extra one (kind add) and the first one of a new store (kind new) are made
-- by the office with dates of their own.
CREATE TABLE supply_requests (
 id BIGSERIAL PRIMARY KEY,
 store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
 window_id BIGINT REFERENCES supply_windows(id) ON DELETE CASCADE,
 kind TEXT NOT NULL DEFAULT '' CHECK (kind IN ('','add','new')),
 -- 0 new, 1 filled by the store, 2 being picked, 3 shipped, 4 received.
 status SMALLINT NOT NULL DEFAULT 0 CHECK (status BETWEEN 0 AND 4),
 date_from DATE,
 date_to DATE CHECK (date_to >= date_from),
 deliver_by DATE,
 -- extended: the store may fill the request till this day (the office extended it or returned the request).
 extended DATE,
 return_reason TEXT NOT NULL DEFAULT '' CHECK (char_length(return_reason) <= 300),
 comment TEXT NOT NULL DEFAULT '' CHECK (char_length(comment) <= 1000),
 -- The days of the statuses.
 opened_on DATE NOT NULL,
 submitted_on DATE,
 picking_on DATE,
 shipped_on DATE,
 received_on DATE,
 -- Who gathered it on the screen of the picking and when.
 picked_by TEXT NOT NULL DEFAULT '',
 picked_at TIMESTAMP,
 UNIQUE (window_id, store_id),
 CHECK ((kind = '') = (window_id IS NOT NULL)),
 CHECK (kind = '' OR (date_from IS NOT NULL AND date_to IS NOT NULL))
);
ALTER SEQUENCE supply_requests_id_seq RESTART WITH 1001;
CREATE INDEX idx_supply_requests_store ON supply_requests (store_id);
CREATE INDEX idx_supply_requests_active ON supply_requests (status) WHERE status < 4;

-- A line: ordered by the store, to ship (the office may correct it), shipped (what the picker gathered, known from the
-- picking on), received; picked — marked by the picker, needed — how many had to be gathered; rest — the rest in the store
-- it tells in the form (kept without an order too).
CREATE TABLE supply_request_items (
 request_id BIGINT NOT NULL REFERENCES supply_requests(id) ON DELETE CASCADE,
 item_id BIGINT NOT NULL REFERENCES supply_items(id) ON DELETE RESTRICT,
 ordered INTEGER NOT NULL DEFAULT 0 CHECK (ordered >= 0),
 to_ship INTEGER NOT NULL DEFAULT 0 CHECK (to_ship >= 0),
 shipped INTEGER CHECK (shipped >= 0),
 received INTEGER CHECK (received >= 0),
 picked BOOLEAN NOT NULL DEFAULT FALSE,
 needed INTEGER CHECK (needed >= 0),
 rest INTEGER CHECK (rest >= 0),
 PRIMARY KEY (request_id, item_id)
);
CREATE INDEX idx_supply_request_items_item ON supply_request_items (item_id);

-- What happened to a request, when (the time of the network) and who did it (a user, a store or the system by its name).
CREATE TABLE supply_history (
 id BIGSERIAL PRIMARY KEY,
 request_id BIGINT NOT NULL REFERENCES supply_requests(id) ON DELETE CASCADE,
 at TIMESTAMP NOT NULL,
 text TEXT NOT NULL,
 author TEXT NOT NULL,
 user_id BIGINT REFERENCES users(id) ON DELETE SET NULL
);
CREATE INDEX idx_supply_history_request ON supply_history (request_id, id);

-- The applications «Хозснабжение» (the office) and «Сборка хозтоваров» (the pickers of the warehouse, by a link of its
-- own). A picker gets the position «Сборщик»: its role opens nothing but the picking.
ALTER TABLE role_apps DROP CONSTRAINT role_apps_app_check;
ALTER TABLE role_apps ADD CONSTRAINT role_apps_app_check CHECK (app IN ('store','stoppers','territory','equipment','sales-plans','merchandiser','pricing','franchise','supplies','supplies-picking'));
INSERT INTO roles(name,title,description) VALUES ('supplies-picker','Сборщик','Сборка заявок на канцелярию и хозтовары на складе') ON CONFLICT (name) DO NOTHING;
INSERT INTO role_apps(role_id,app) SELECT id,'supplies-picking' FROM roles WHERE name='supplies-picker' ON CONFLICT DO NOTHING;
INSERT INTO positions(name,title) VALUES ('supplies-picker','Сборщик') ON CONFLICT (name) DO NOTHING;
INSERT INTO position_roles(position_id,role_id) SELECT p.id,r.id FROM positions p, roles r WHERE p.name='supplies-picker' AND r.name='supplies-picker' ON CONFLICT DO NOTHING;
