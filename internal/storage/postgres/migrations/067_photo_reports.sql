-- «Фотоотчёты»: a store takes photos of its equipment and of the areas switched on for it, the territorial manager accepts the
-- report or asks to take some photos again. The rules of shooting an equipment are of its type: frames and hint are there
-- already, orient — how to hold the phone (v, h, empty — any), dist_from and dist_to — the distance in metres.
ALTER TABLE equipment_types ADD COLUMN orient TEXT NOT NULL DEFAULT '' CHECK (orient IN ('','v','h'));
ALTER TABLE equipment_types ADD COLUMN dist_from NUMERIC(3,1) CHECK (dist_from BETWEEN 0.1 AND 50);
ALTER TABLE equipment_types ADD COLUMN dist_to NUMERIC(3,1) CHECK (dist_to BETWEEN 0.1 AND 50);
ALTER TABLE equipment_types ADD CONSTRAINT equipment_types_dist_check CHECK ((dist_from IS NULL) = (dist_to IS NULL) AND (dist_from IS NULL OR dist_from <= dist_to));
UPDATE equipment_types SET orient='v',dist_from=1.5,dist_to=2 WHERE name IN ('Холодильный шкаф','Морозильный шкаф');
UPDATE equipment_types SET orient='h',dist_from=2,dist_to=3 WHERE name='Стеллаж пристенный';
UPDATE equipment_types SET dist_from=2,dist_to=2 WHERE name='Промо-стойка';

-- The areas of a store to shoot, one list for the network. sample is the set of the examples of the instruction («верно»,
-- «неверно») kept by the site, empty — no examples.
CREATE TABLE photo_areas (
 id BIGSERIAL PRIMARY KEY,
 name TEXT NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 60),
 frames SMALLINT NOT NULL DEFAULT 1 CHECK (frames BETWEEN 1 AND 6),
 orient TEXT NOT NULL DEFAULT '' CHECK (orient IN ('','v','h')),
 dist_from NUMERIC(3,1) CHECK (dist_from BETWEEN 0.1 AND 50),
 dist_to NUMERIC(3,1) CHECK (dist_to BETWEEN 0.1 AND 50),
 hint TEXT NOT NULL DEFAULT '' CHECK (char_length(hint) <= 500),
 sample TEXT NOT NULL DEFAULT '',
 updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
 updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 CHECK ((dist_from IS NULL) = (dist_to IS NULL) AND (dist_from IS NULL OR dist_from <= dist_to))
);
CREATE UNIQUE INDEX idx_photo_areas_name ON photo_areas (lower(name));
INSERT INTO photo_areas(name,frames,orient,dist_from,dist_to,hint,sample) VALUES
 ('Прикассовая зона',1,'',1,2,'Видны названия продукции и ценники, кадр не обрезан.','ca'),
 ('Общий обзор зала',2,'',NULL,NULL,'Торговый зал с разных углов, с полом и потолком.','ha'),
 ('Вывеска и вход',2,'',NULL,NULL,'Вход в магазин снаружи, вывеска и режим работы.','en'),
 ('Вывеска в тёмное время',1,'',5,6,'Вывеска целиком, с включённой подсветкой. Снимите накануне вечером.','ni'),
 ('Рабочее место продавца',2,'',1,1,'Стол со стороны продавца с открытыми дверцами тумбы. Отдельный кадр — устройства на столе и стойка дисплеев.','de'),
 ('Журнал температур',1,'',NULL,NULL,'Лист журнала целиком, записи можно прочитать.','jt'),
 ('Журнал уборки',1,'',NULL,NULL,'Лист журнала целиком, записи можно прочитать.','jc'),
 ('Витрина со стороны галереи',1,'h',3,4,'Витрина целиком из галереи ТЦ: чистое стекло, плакаты текущей акции.','');

-- An area at a store: is_on — the store shoots it, comment — what matters at this store. The comment stays when the area is
-- switched off.
CREATE TABLE photo_area_stores (
 area_id BIGINT NOT NULL REFERENCES photo_areas(id) ON DELETE CASCADE,
 store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
 is_on BOOLEAN NOT NULL DEFAULT false,
 comment TEXT NOT NULL DEFAULT '' CHECK (char_length(comment) <= 300),
 PRIMARY KEY (area_id, store_id)
);
INSERT INTO photo_area_stores(area_id,store_id,is_on) SELECT a.id,s.id,true FROM photo_areas a CROSS JOIN stores s
 WHERE a.name IN ('Прикассовая зона','Общий обзор зала','Вывеска и вход','Рабочее место продавца','Журнал температур','Журнал уборки');

-- One report of a store and a day of the task. Status: draft — being shot, sent — to be checked, retake — some photos are to be
-- taken again, ok — accepted. items — what was to be shot, kept when the report is sent. round grows with every retake;
-- remarks are [{round, object, frame, extra, text}], skipped — {object: why it was not shot}, late — {reason, till, at}.
CREATE TABLE photo_reports (
 id BIGSERIAL PRIMARY KEY,
 store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
 day DATE NOT NULL,
 task_id BIGINT REFERENCES tasks(id) ON DELETE SET NULL,
 status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','sent','retake','ok')),
 due TIMESTAMP NOT NULL,
 round SMALLINT NOT NULL DEFAULT 0 CHECK (round >= 0),
 items JSONB,
 remarks JSONB NOT NULL DEFAULT '[]',
 skipped JSONB NOT NULL DEFAULT '{}',
 late JSONB,
 employee TEXT NOT NULL DEFAULT '' CHECK (char_length(employee) <= 200),
 sent_at TIMESTAMP,
 redone_at TIMESTAMP,
 retake_at TIMESTAMP,
 checked_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
 checked_at TIMESTAMP,
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 UNIQUE (store_id, day),
 CHECK ((status = 'draft') = (sent_at IS NULL) AND (status = 'draft') = (items IS NULL))
);
CREATE INDEX idx_photo_reports_day ON photo_reports (day);

-- The photos: object is e<unit> of the equipment, a<area> or problem (note — what is wrong there), frame counts from 0, those
-- beyond the frames of the object are additional. The photo of a later round takes the place of the earlier one, which
-- stays as a previous photo.
CREATE TABLE photo_report_shots (
 id UUID PRIMARY KEY,
 report_id BIGINT NOT NULL REFERENCES photo_reports(id) ON DELETE CASCADE,
 object TEXT NOT NULL CHECK (object ~ '^([ea][0-9]{1,18}|problem)$'),
 frame SMALLINT NOT NULL CHECK (frame BETWEEN 0 AND 29),
 round SMALLINT NOT NULL DEFAULT 0,
 s3_key TEXT NOT NULL,
 content_type TEXT NOT NULL,
 size INTEGER NOT NULL CHECK (size > 0),
 note TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
 taken_at TIMESTAMP NOT NULL,
 created_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
 UNIQUE (report_id, object, frame, round)
);

ALTER TABLE task_types DROP CONSTRAINT task_types_service_check;
ALTER TABLE task_types ADD CONSTRAINT task_types_service_check CHECK (service IN ('cash_collection','price_print','without_service','stoppers','shelf_life','photo_report'));
-- The type without a schedule: no store gets the task until the administration gives it one.
INSERT INTO task_types(name,short_name,service,color,color_dark,sort_order)
 SELECT 'Фотоотчёт','Фото','photo_report','#5B4FC4','#A79EF5',60 WHERE NOT EXISTS(SELECT 1 FROM task_types WHERE service='photo_report' OR name='Фотоотчёт');
