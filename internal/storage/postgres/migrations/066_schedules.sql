-- «Графики и табели» of «АРМ ТУ». The plan of a day follows the rule of the executor (executors.rule); a row of work_shifts
-- is the day changed by hand: an absence, a shift in store_id, or a day off (neither).
CREATE TABLE work_shifts (
 executor_id BIGINT NOT NULL REFERENCES executors(id) ON DELETE CASCADE,
 day DATE NOT NULL,
 store_id UUID REFERENCES stores(id) ON DELETE CASCADE,
 absence TEXT NOT NULL DEFAULT '' CHECK (absence IN ('','vacation','sick','trip')),
 updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
 updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 PRIMARY KEY (executor_id, day),
 CHECK (absence = '' OR store_id IS NULL)
);
CREATE INDEX idx_work_shifts_day ON work_shifts (day);

-- The day of the timesheet corrected by hand over the marks of the badge: the code of the unified form and the hours.
CREATE TABLE timesheet_days (
 executor_id BIGINT NOT NULL REFERENCES executors(id) ON DELETE CASCADE,
 day DATE NOT NULL,
 code TEXT NOT NULL CHECK (code IN ('Я','В','ОТ','Б','К','ДО','ПР','НН')),
 hours NUMERIC(4,1) NOT NULL DEFAULT 0 CHECK (hours BETWEEN 0 AND 24),
 comment TEXT NOT NULL DEFAULT '' CHECK (char_length(comment) <= 500),
 updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
 updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 PRIMARY KEY (executor_id, day)
);
CREATE INDEX idx_timesheet_days_day ON timesheet_days (day);

-- The timesheets handed over to the accounting: one of a store and a period, a new one replaces it. sig is the contents
-- handed over: when the timesheet differs from it now, it was changed after.
CREATE TABLE timesheet_exports (
 store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
 date_from DATE NOT NULL,
 date_to DATE NOT NULL,
 sig TEXT NOT NULL CHECK (char_length(sig) <= 100),
 exported_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
 exported_at TIMESTAMP NOT NULL,
 PRIMARY KEY (store_id, date_from, date_to),
 CHECK (date_from <= date_to)
);
