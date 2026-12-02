-- Sales plans (планы продаж): the plan of a store for a month, in whole rubles. A month's plan is uploaded from an
-- Excel file in the office; a new upload replaces the plan of the month as a whole (manual edits included). An admin
-- may correct the plan of a store by hand: amount is then the plan in force and file_amount stays what the file
-- had (NULL: the store was not in the file); amount NULL means the plan was removed by hand. Every upload and every
-- edit is kept in sales_plan_uploads; the plan of a month in force comes from its latest file upload.
-- periods: the parts of the month in the file, [{"from":1,"to":17,"amount":…},…] (empty: the plan of a day is the
-- plan of the month divided by its days); the plan of a day takes the share of its period in the plan in force.
-- A month before the current one is closed: its plan is not edited, formed or split by day, and an upload for it
-- is confirmed separately (with its reason).

CREATE TABLE sales_plan_uploads (
 id BIGSERIAL PRIMARY KEY,
 year INT NOT NULL CHECK (year BETWEEN 2000 AND 2100),
 month INT NOT NULL CHECK (month BETWEEN 1 AND 12),
 kind TEXT NOT NULL CHECK (kind IN ('file','edit')),
 -- file: the name of the uploaded file (empty for an edit); a plan formed from another month has its label here.
 file TEXT NOT NULL DEFAULT '' CHECK (char_length(file) <= 255),
 -- reason: why the plan of a closed (past) month was uploaded; such an upload is confirmed separately.
 reason TEXT NOT NULL DEFAULT '' CHECK (char_length(reason) <= 200),
 -- An edit: the store and its plan before and after (NULL: no plan).
 store_id UUID REFERENCES stores(id) ON DELETE SET NULL,
 old_amount BIGINT,
 new_amount BIGINT,
 -- A file upload: how many stores got a plan and the total.
 stores INT NOT NULL DEFAULT 0,
 amount BIGINT NOT NULL DEFAULT 0,
 user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
 at TIMESTAMP NOT NULL
);
CREATE INDEX idx_sales_plan_uploads_month ON sales_plan_uploads (year, month, kind, id);

CREATE TABLE sales_plans (
 year INT NOT NULL,
 month INT NOT NULL CHECK (month BETWEEN 1 AND 12),
 store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
 amount BIGINT CHECK (amount > 0),
 file_amount BIGINT CHECK (file_amount > 0),
 edited_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
 edited_at TIMESTAMP,
 periods JSONB NOT NULL DEFAULT '[]',
 PRIMARY KEY (year, month, store_id),
 CHECK (amount IS NOT NULL OR file_amount IS NOT NULL)
);
CREATE INDEX idx_sales_plans_store ON sales_plans (store_id, year, month);

-- Plans by day (планы по дням): how the plan of a store for a month is spread over its days. weights holds a
-- coefficient per day of the month (day 1 first, their sum above zero); the plan of a day is the plan of the month
-- in force split by them in whole rubles (the days add up to the plan), so the split stays and follows the plan when
-- the plan is edited or uploaded again. method: even (поровну), week (по дням недели; week holds the coefficients
-- of Monday..Sunday), custom (свои коэффициенты), file (коэффициенты из Excel). Without a split the plan of a day
-- comes from the periods of the file or the plan of the month divided by its days.
CREATE TABLE sales_plan_days (
 year INT NOT NULL CHECK (year BETWEEN 2000 AND 2100),
 month INT NOT NULL CHECK (month BETWEEN 1 AND 12),
 store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
 method TEXT NOT NULL CHECK (method IN ('even','week','custom','file')),
 weights JSONB NOT NULL,
 week JSONB,
 user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
 at TIMESTAMP NOT NULL,
 PRIMARY KEY (year, month, store_id)
);

-- The widget of the store dashboard reads the sales of a store for a day.
CREATE INDEX IF NOT EXISTS idx_receipts_store_date ON receipts (store_id, date);
CREATE INDEX IF NOT EXISTS idx_ecom_orders_store_delivery ON ecom_orders (store_id, delivery_date);
CREATE INDEX IF NOT EXISTS idx_retail_sales_reports_store ON retail_sales_reports (store_id, shift_date);
