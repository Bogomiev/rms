-- «Журналы температур»: a store measures its cooled equipment twice a day (morning, evening) and controls the units out of
-- their mode every 30 minutes (control). A check is what an employee handed in at once: day and taken_at are of the
-- timezone of the network, due — the deadline of the slot at that moment (the hours of a store may change later), room — the
-- temperature of the room, employee — by the badge. A slot is handed in once a day; fixed_at — it was corrected before
-- the deadline (taken_at stays).
CREATE TABLE temperature_checks (
 id BIGSERIAL PRIMARY KEY,
 store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
 day DATE NOT NULL,
 slot TEXT NOT NULL CHECK (slot IN ('morning','evening','control')),
 taken_at TIMESTAMP NOT NULL,
 due TIMESTAMP,
 fixed_at TIMESTAMP,
 room NUMERIC(3,1) CHECK (room BETWEEN -60 AND 45),
 employee TEXT NOT NULL CHECK (btrim(employee) <> '' AND char_length(employee) <= 200),
 user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 CHECK ((slot = 'control') = (room IS NULL) AND (slot = 'control') = (due IS NULL))
);
CREATE UNIQUE INDEX idx_temperature_checks_slot ON temperature_checks (store_id, day, slot) WHERE slot <> 'control';
CREATE INDEX idx_temperature_checks_day ON temperature_checks (day, store_id);

-- What a check says of each unit: value, or none when the unit does not work (state off). state is judged by the mode of
-- the unit at that moment and stays when the mode changes: ok, warn (out of the allowed range), crit (beyond the alarm
-- threshold). reported — the store told the territorial manager. taken_at repeats the check: the last reading of a unit is
-- found by the index.
CREATE TABLE temperature_readings (
 check_id BIGINT NOT NULL REFERENCES temperature_checks(id) ON DELETE CASCADE,
 unit_id INT NOT NULL REFERENCES store_equipment(id) ON DELETE CASCADE,
 taken_at TIMESTAMP NOT NULL,
 value NUMERIC(3,1) CHECK (value BETWEEN -60 AND 45),
 state TEXT NOT NULL CHECK (state IN ('ok','warn','crit','off')),
 reported BOOLEAN NOT NULL DEFAULT false,
 PRIMARY KEY (check_id, unit_id),
 CHECK ((state = 'off') = (value IS NULL))
);
CREATE INDEX idx_temperature_readings_unit ON temperature_readings (unit_id, taken_at DESC);
