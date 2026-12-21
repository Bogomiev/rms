-- «АРМ товароведа» → «Заявки»: a store is assigned to a manager of the department — a user given the application
-- «АРМ товароведа» — who handles its requests (the filter «Мои» of the list); NULL — not assigned. The assignment is
-- shared by all the users of the application.
ALTER TABLE stores ADD COLUMN IF NOT EXISTS merchandiser_id BIGINT REFERENCES users(id) ON DELETE SET NULL;
