-- «АРМ товароведа» → «Правила и сроки»: the typical reasons a store chooses in a request and the rules by which RMS
-- approves the requests itself. Until the office turns the rules on (shelf_life_settings.approve_by_rules) everything
-- works as before: any markdown is approved 20 minutes after it is sent, the stores choose no reason.

-- other: «Другое» — one per kind, always there, needs a comment and is decided by the office only.
CREATE TABLE request_reasons (
 id BIGSERIAL PRIMARY KEY,
 kind TEXT NOT NULL CHECK (kind IN ('markdown','return','writeoff')),
 name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
 enabled BOOLEAN NOT NULL DEFAULT true,
 other BOOLEAN NOT NULL DEFAULT false,
 CHECK (NOT other OR enabled)
);
CREATE UNIQUE INDEX idx_request_reasons_name ON request_reasons (kind, lower(name));
CREATE UNIQUE INDEX idx_request_reasons_other ON request_reasons (kind) WHERE other;

-- A rule approves a request whose reason is one of reasons and which meets all the conditions: the shelf life (life:
-- '' — any, 'item' — by the rule of the product, 'days' — the days left compared with days), a photo, the sum by the
-- current price not above max_sum. discount — of a markdown; delay — minutes after the request is sent; review — the
-- request is shown to the office as approved automatically and not checked. The product with the automatic approval
-- uses the rule chosen for it (shelf_life_rules.rule -> part -> rule), otherwise the default one of the kind.
CREATE TABLE request_rules (
 id BIGSERIAL PRIMARY KEY,
 kind TEXT NOT NULL CHECK (kind IN ('markdown','return','writeoff')),
 code TEXT NOT NULL UNIQUE,
 enabled BOOLEAN NOT NULL DEFAULT true,
 is_default BOOLEAN NOT NULL DEFAULT false,
 reasons BIGINT[] NOT NULL CHECK (cardinality(reasons) > 0),
 life TEXT NOT NULL DEFAULT '' CHECK (life IN ('','item','days')),
 days INTEGER CHECK (days BETWEEN 0 AND 9999),
 photo BOOLEAN NOT NULL DEFAULT false,
 max_sum NUMERIC(12,2) CHECK (max_sum > 0),
 discount SMALLINT CHECK (discount BETWEEN 1 AND 99),
 review BOOLEAN NOT NULL DEFAULT true,
 delay INTEGER NOT NULL DEFAULT 15 CHECK (delay BETWEEN 0 AND 1440),
 updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
 updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 CHECK ((life = 'days') = (days IS NOT NULL)),
 CHECK (kind <> 'writeoff' OR life <> 'days'),
 CHECK ((kind = 'markdown') = (discount IS NOT NULL))
);
CREATE UNIQUE INDEX idx_request_rules_default ON request_rules (kind) WHERE is_default;

INSERT INTO request_reasons(kind,name,other) VALUES
 ('markdown','Истекает срок',false),('markdown','Повреждена упаковка',false),('markdown','Нарушен внешний вид',false),('markdown','Другое',true),
 ('return','Брак поставщика',false),('return','Отзыв партии поставщиком',false),('return','Нарушение температуры при доставке',false),('return','Другое',true),
 ('writeoff','Истёк срок годности',false),('writeoff','Порча / брак',false),('writeoff','Бой / повреждение',false),('writeoff','Другое',true);
-- The rule of the returns is off: the office decides whether to approve the returns without it.
INSERT INTO request_rules(kind,code,enabled,is_default,reasons,life,photo,max_sum,discount)
 SELECT v.kind,v.code,v.enabled,true,ARRAY[r.id],v.life,true,v.max_sum::numeric,v.discount::smallint
 FROM (VALUES ('markdown','У-1',true,'Истекает срок','item',NULL,'30'),('return','В-1',false,'Брак поставщика','','10000',NULL),('writeoff','С-1',true,'Истёк срок годности','item',NULL,NULL))
 v(kind,code,enabled,reason,life,max_sum,discount) JOIN request_reasons r ON r.kind=v.kind AND r.name=v.reason;

-- approve_by_rules: the stores choose a reason and the rules approve the requests. discounts: the variants of the
-- markdown the office chooses from ("default" — the index of the one offered first).
ALTER TABLE shelf_life_settings ADD COLUMN approve_by_rules BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE shelf_life_settings ADD COLUMN discounts JSONB NOT NULL DEFAULT
 '{"list":[{"name":"Небольшая","percent":20,"on":true},{"name":"Стандартная","percent":30,"on":true},{"name":"Большая","percent":50,"on":true},{"name":"Максимальная","percent":70,"on":true},{"name":"Последний день","percent":80,"on":false}],"default":1}';

-- rule_id: the rule that approved the request; review: whether it is shown for the check (as the rule was then);
-- judged_at: the rules looked at the request once — not approved then, it waits for the office.
ALTER TABLE markdowns ADD COLUMN reason_id BIGINT REFERENCES request_reasons(id) ON DELETE RESTRICT;
ALTER TABLE markdowns ADD COLUMN rule_id BIGINT REFERENCES request_rules(id) ON DELETE RESTRICT;
ALTER TABLE markdowns ADD COLUMN review BOOLEAN;
ALTER TABLE markdowns ADD COLUMN judged_at TIMESTAMP;
CREATE INDEX idx_markdowns_reason ON markdowns (reason_id) WHERE reason_id IS NOT NULL;
CREATE INDEX idx_markdowns_rule ON markdowns (rule_id) WHERE rule_id IS NOT NULL;
ALTER TABLE markdown_history ADD COLUMN rule_id BIGINT REFERENCES request_rules(id) ON DELETE RESTRICT;
CREATE INDEX idx_markdown_history_rule ON markdown_history (rule_id, at) WHERE rule_id IS NOT NULL;
