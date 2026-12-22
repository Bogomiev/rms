-- «АРМ товароведа» → «Заявки» (the second prototype). The personal settings of a user in the application — «Магазины»,
-- the favourite stores, «Показывать завершённые» and the days of the finished ones — are kept by RMS: they follow the
-- user to another device. NULL — the user has not changed them yet.
ALTER TABLE users ADD COLUMN IF NOT EXISTS merchandiser_settings JSONB;
-- held: the office stopped the automatic approval of a pending markdown («Не согласовывать автоматически»); the request
-- stays pending (manual), the history keeps who did it.
ALTER TABLE markdown_history DROP CONSTRAINT markdown_history_status_check;
ALTER TABLE markdown_history ADD CONSTRAINT markdown_history_status_check CHECK (status IN ('pending','approved','rejected','done','cancelled','held'));
