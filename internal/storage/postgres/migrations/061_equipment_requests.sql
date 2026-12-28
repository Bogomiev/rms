-- «Заявки» of the equipment: the work of the technical service on the units out of their mode. A request appears with a
-- reading of the store (it does not work, the restart did not help, the store asked for it) and is closed by a reading
-- that shows the norm. All the stamps are of the timezone of the network.

-- The contractors; a store has one of them at most. days — the usual term of the work.
CREATE TABLE equipment_contractors (
 id BIGSERIAL PRIMARY KEY,
 name TEXT NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 100),
 contact TEXT NOT NULL DEFAULT '' CHECK (char_length(contact) <= 100),
 phone TEXT NOT NULL DEFAULT '' CHECK (char_length(phone) <= 40),
 email TEXT NOT NULL DEFAULT '' CHECK (char_length(email) <= 100),
 days SMALLINT NOT NULL CHECK (days BETWEEN 1 AND 60),
 note TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
 active BOOLEAN NOT NULL DEFAULT true,
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX idx_equipment_contractors_name ON equipment_contractors (lower(btrim(name)));
CREATE TABLE equipment_contractor_stores (
 store_id UUID PRIMARY KEY REFERENCES stores(id) ON DELETE CASCADE,
 contractor_id BIGINT NOT NULL REFERENCES equipment_contractors(id) ON DELETE CASCADE
);

-- What is known of a technician besides the user: the phone and the regions (none — all of them).
CREATE TABLE technicians (
 user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 phone TEXT NOT NULL DEFAULT '' CHECK (char_length(phone) <= 40)
);
CREATE TABLE technician_regions (
 user_id BIGINT NOT NULL REFERENCES technicians(user_id) ON DELETE CASCADE,
 region_id BIGINT NOT NULL REFERENCES regions(id) ON DELETE CASCADE,
 PRIMARY KEY (user_id, region_id)
);

-- A request; its number for people is DDMM-seq of the day it was opened. off — the unit does not work (else it is out of
-- its mode). new — nobody has taken it, work — a technician has, back — out of order again after the repair, ext — a
-- contractor has it till due, part — waits for a part till due, repl — the unit is to be replaced, check — repaired, waits
-- for a reading of the store, done — closed. visit — the technician comes by that time. version guards the changes made at once.
CREATE TABLE equipment_requests (
 id BIGSERIAL PRIMARY KEY,
 day DATE NOT NULL,
 seq INT NOT NULL CHECK (seq > 0),
 store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
 unit_id INT NOT NULL REFERENCES store_equipment(id) ON DELETE CASCADE,
 status TEXT NOT NULL CHECK (status IN ('new','work','back','ext','part','repl','check','done')),
 off BOOLEAN NOT NULL,
 opened_at TIMESTAMP NOT NULL,
 technician_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
 contractor_id BIGINT REFERENCES equipment_contractors(id) ON DELETE RESTRICT,
 visit TIMESTAMP,
 due DATE,
 part TEXT NOT NULL DEFAULT '' CHECK (char_length(part) <= 200),
 repaired_at TIMESTAMP,
 closed_at TIMESTAMP,
 version INT NOT NULL DEFAULT 1,
 UNIQUE (day, seq),
 CHECK ((status = 'done') = (closed_at IS NOT NULL)),
 CHECK (status <> 'ext' OR contractor_id IS NOT NULL AND due IS NOT NULL)
);
CREATE UNIQUE INDEX idx_equipment_requests_open ON equipment_requests (unit_id) WHERE status <> 'done';
CREATE INDEX idx_equipment_requests_unit ON equipment_requests (unit_id);
CREATE INDEX idx_equipment_requests_closed ON equipment_requests (closed_at) WHERE status = 'done';

-- What happened to a request and who did it.
CREATE TABLE equipment_request_events (
 id BIGSERIAL PRIMARY KEY,
 request_id BIGINT NOT NULL REFERENCES equipment_requests(id) ON DELETE CASCADE,
 at TIMESTAMP NOT NULL,
 text TEXT NOT NULL,
 author TEXT NOT NULL,
 user_id BIGINT REFERENCES users(id) ON DELETE SET NULL
);
CREATE INDEX idx_equipment_request_events ON equipment_request_events (request_id, id);

-- The page of a technician («Заявки мастера», a link of its own) and the position «Мастер», which opens nothing but it.
ALTER TABLE role_apps DROP CONSTRAINT role_apps_app_check;
ALTER TABLE role_apps ADD CONSTRAINT role_apps_app_check CHECK (app IN ('store','stoppers','territory','equipment','sales-plans','merchandiser','pricing','franchise','supplies','supplies-picking','equipment-service'));
INSERT INTO roles(name,title,description) VALUES ('technician','Мастер','Ремонт оборудования магазинов по заявкам') ON CONFLICT (name) DO NOTHING;
INSERT INTO role_apps(role_id,app) SELECT id,'equipment-service' FROM roles WHERE name='technician' ON CONFLICT DO NOTHING;
INSERT INTO positions(name,title) VALUES ('technician','Мастер') ON CONFLICT (name) DO NOTHING;
INSERT INTO position_roles(position_id,role_id) SELECT p.id,r.id FROM positions p, roles r WHERE p.name='technician' AND r.name='technician' ON CONFLICT DO NOTHING;
