-- Сроки годности («АРМ товароведа» → «Сроки годности» and the store task «Контроль сроков годности»).

-- The markdown schemes: steps [{"percent":20},{"days":10,"percent":30}] — the first from the start of the markdown (its
-- days are set in the rule), the next ones that many days before the expiry.
CREATE TABLE markdown_schemes (
 id BIGSERIAL PRIMARY KEY,
 steps JSONB NOT NULL,
 updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT INTO markdown_schemes(steps) VALUES
 ('[{"percent":20}]'), ('[{"percent":30}]'), ('[{"percent":50}]'),
 ('[{"percent":20},{"days":10,"percent":30}]'), ('[{"percent":20},{"days":5,"percent":40}]'),
 ('[{"percent":30},{"days":2,"percent":50}]'), ('[{"percent":15},{"days":14,"percent":25},{"days":7,"percent":40}]');

-- The rules of a group of the product hierarchy of 1C or of a product (exactly one). rule holds the parts set here
-- (accept, task, return, markdown, writeoff); a part not set is taken from the nearest group above. shelf_life — the
-- shelf life set by the producer, in days (a product only).
CREATE TABLE shelf_life_rules (
 id BIGSERIAL PRIMARY KEY,
 hierarchy_id UUID REFERENCES product_hierarchy(id) ON DELETE CASCADE,
 product_id UUID REFERENCES products(id) ON DELETE CASCADE,
 shelf_life INTEGER CHECK (shelf_life BETWEEN 1 AND 9999),
 rule JSONB NOT NULL DEFAULT '{}',
 updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
 updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 CHECK ((hierarchy_id IS NULL) <> (product_id IS NULL)),
 CHECK (shelf_life IS NULL OR product_id IS NOT NULL)
);
CREATE UNIQUE INDEX idx_shelf_life_rules_hierarchy ON shelf_life_rules (hierarchy_id) WHERE hierarchy_id IS NOT NULL;
CREATE UNIQUE INDEX idx_shelf_life_rules_product ON shelf_life_rules (product_id) WHERE product_id IS NOT NULL;

-- The settings of the section (one row): the classes of the shelf life [{"name":"Короткий","days":15,"on":true}, …]
-- (the last one has no days) and the time the store task is due by.
CREATE TABLE shelf_life_settings (
 id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
 classes JSONB NOT NULL,
 task_due TIME NOT NULL DEFAULT '12:00'
);
INSERT INTO shelf_life_settings(classes) VALUES ('[{"name":"Ультракороткий","days":5,"on":true},{"name":"Короткий","days":15,"on":true},{"name":"Средний","days":60,"on":true},{"name":"Длительный","days":180,"on":true},{"name":"Сверхдлительный","on":true}]');

-- The positions of a store task «Контроль сроков годности», fixed when the task is created; checked_at — the store saved
-- the dates of the position.
CREATE TABLE shelf_life_task_items (
 task_id BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
 product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
 source TEXT NOT NULL DEFAULT 'rule' CHECK (source IN ('rule','added')),
 checked_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
 checked_at TIMESTAMP,
 PRIMARY KEY (task_id, product_id)
);
CREATE INDEX idx_shelf_life_task_items_product ON shelf_life_task_items (product_id);

-- The dates found by the store: the production date and the quantity with it; action — the request made for them
-- (markdown, return, writeoff; markdown_id — the request), none — they stay on sale. The earliest date on sale
-- (no action or a markdown) is the date of the next control.
CREATE TABLE shelf_life_lots (
 id BIGSERIAL PRIMARY KEY,
 task_id BIGINT NOT NULL,
 product_id UUID NOT NULL,
 produced DATE NOT NULL,
 quantity NUMERIC(12,3) NOT NULL CHECK (quantity >= 0),
 action TEXT CHECK (action IN ('markdown','return','writeoff')),
 markdown_id BIGINT REFERENCES markdowns(id) ON DELETE SET NULL,
 FOREIGN KEY (task_id, product_id) REFERENCES shelf_life_task_items(task_id, product_id) ON DELETE CASCADE,
 UNIQUE (task_id, product_id, produced)
);
CREATE INDEX idx_shelf_life_lots_markdown ON shelf_life_lots (markdown_id) WHERE markdown_id IS NOT NULL;

ALTER TABLE task_types DROP CONSTRAINT task_types_service_check;
ALTER TABLE task_types ADD CONSTRAINT task_types_service_check CHECK (service IN ('cash_collection','price_print','without_service','stoppers','shelf_life'));
INSERT INTO task_types (name,short_name,service,color,color_dark,sort_order)
VALUES ('Контроль сроков годности','Сроки годности','shelf_life','#E3F4E9','#17331F',0) ON CONFLICT (name) DO NOTHING;
