-- Equipment types: the default temperature mode of store equipment and the rules of shooting it with the bot.
-- class is cool (охлаждение), low (низкотемпературное), frz (заморозка) or none (без охлаждения); a type of
-- class none has no temperature mode, the others have one: temp_set (уставка) inside temp_lo…temp_hi
-- (допустимо), optional alarm thresholds below temp_lo and above temp_hi, and the minutes the temperature
-- may stay beyond a threshold before it is an alarm. code (up to 3 characters) marks the type on the plan;
-- empty — the number of the type within its storage group. color is a key of the palette of the page.
CREATE TABLE equipment_types (
 id SMALLSERIAL PRIMARY KEY,
 name TEXT NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 60),
 class TEXT NOT NULL CHECK (class IN ('cool','low','frz','none')),
 temp_set NUMERIC(3,1),
 temp_lo NUMERIC(3,1),
 temp_hi NUMERIC(3,1),
 alarm_lo NUMERIC(3,1),
 alarm_hi NUMERIC(3,1),
 alarm_delay SMALLINT CHECK (alarm_delay BETWEEN 0 AND 1440),
 code TEXT NOT NULL DEFAULT '' CHECK (char_length(code) <= 3),
 color TEXT NOT NULL DEFAULT 'gray' CHECK (color IN ('teal','blue','purple','pink','green','yellow','brown','orange','red','gray')),
 frames SMALLINT NOT NULL DEFAULT 1 CHECK (frames BETWEEN 1 AND 6),
 hint TEXT NOT NULL DEFAULT '' CHECK (char_length(hint) <= 200),
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 update_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 CHECK (CASE WHEN class = 'none'
  THEN temp_set IS NULL AND temp_lo IS NULL AND temp_hi IS NULL AND alarm_lo IS NULL AND alarm_hi IS NULL AND alarm_delay IS NULL
  ELSE temp_set IS NOT NULL AND temp_lo IS NOT NULL AND temp_hi IS NOT NULL AND alarm_delay IS NOT NULL
   AND temp_lo < temp_hi AND temp_set BETWEEN temp_lo AND temp_hi
   AND (alarm_lo IS NULL OR alarm_lo < temp_lo) AND (alarm_hi IS NULL OR alarm_hi > temp_hi) END),
 CHECK (temp_set BETWEEN -60 AND 40 AND temp_lo BETWEEN -60 AND 40 AND temp_hi BETWEEN -60 AND 40
  AND alarm_lo BETWEEN -60 AND 40 AND alarm_hi BETWEEN -60 AND 40)
);
CREATE UNIQUE INDEX idx_equipment_types_name ON equipment_types (lower(name));
CREATE TRIGGER equipment_types_update_at BEFORE UPDATE ON equipment_types FOR EACH ROW EXECUTE FUNCTION touch_task_update_at();
-- The types of the equipment prototype.
INSERT INTO equipment_types (name,class,temp_set,temp_lo,temp_hi,alarm_lo,alarm_hi,alarm_delay,color,frames,hint) VALUES
 ('Холодильный шкаф','cool',2,0,4,-2,6,30,'teal',2,'Открыть дверь, снимать все полки сверху вниз'),
 ('Морозильный шкаф','frz',-20,-22,-18,NULL,-15,20,'blue',2,'Снимать через стекло без вспышки, затем с открытой дверью'),
 ('Морозильный ларь','frz',-20,-24,-18,NULL,-15,20,'purple',1,'Сверху, крышка открыта, видны все корзины'),
 ('Витрина холодильная','cool',2,0,5,-2,7,30,'green',2,'Со стороны покупателя, ценники в кадре'),
 ('Витрина для икры','low',-2,-4,0,-6,2,15,'pink',2,'Со стороны покупателя, крышки банок видны'),
 ('Стеллаж пристенный','none',NULL,NULL,NULL,NULL,NULL,NULL,'gray',2,'Весь стеллаж в кадре, затем нижние полки отдельно'),
 ('Полка навесная','none',NULL,NULL,NULL,NULL,NULL,NULL,'brown',1,'Полка целиком с ценниками'),
 ('Промо-стойка','none',NULL,NULL,NULL,NULL,NULL,NULL,'yellow',1,'Стойка целиком, все ярусы');

-- The default equipment type of a storage group: in a store the products of the group go to equipment of
-- this type. The type must suit the group: a group without cooling — a type without a temperature mode;
-- otherwise the whole allowed range of the type lies within the conditions of the group.
ALTER TABLE storage_groups ADD COLUMN default_type_id SMALLINT REFERENCES equipment_types(id) ON DELETE SET NULL;
UPDATE storage_groups g SET default_type_id=t.id FROM equipment_types t
 WHERE (g.name,t.name) IN (('Икра','Витрина для икры'),('Охлаждённая гастрономия','Холодильный шкаф'),('Заморозка','Морозильный шкаф'),
  ('Рыба копчёная и солёная','Холодильный шкаф'),('Сухая полка','Стеллаж пристенный'));
