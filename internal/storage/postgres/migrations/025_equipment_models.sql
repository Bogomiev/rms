-- Equipment models: a model belongs to an equipment type and by default takes its temperature mode. A model of a
-- cooled type may have the manufacturer's passport range (pass_lo…pass_hi) and its own mode (the temp_* and
-- alarm_* columns, as in equipment_types; all NULL — the mode of the type). A model of a type without cooling has
-- neither. Dimensions are width × depth × height in mm (the plan of a store uses width and depth).
-- Every type has one standard model (standard): it is used when the exact model is unknown, so the equipment is
-- still counted with the size and the mode of the type. RMS creates it with the type and deletes it with the type.
CREATE TABLE equipment_models (
 id SERIAL PRIMARY KEY,
 type_id SMALLINT NOT NULL REFERENCES equipment_types(id) ON DELETE RESTRICT,
 name TEXT NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 80),
 standard BOOLEAN NOT NULL DEFAULT false,
 manufacturer TEXT NOT NULL DEFAULT '' CHECK (char_length(manufacturer) <= 60),
 doors SMALLINT NOT NULL DEFAULT 0 CHECK (doors BETWEEN 0 AND 20),
 shelves SMALLINT NOT NULL DEFAULT 0 CHECK (shelves BETWEEN 0 AND 50),
 width_mm INT CHECK (width_mm BETWEEN 1 AND 20000),
 depth_mm INT CHECK (depth_mm BETWEEN 1 AND 20000),
 height_mm INT CHECK (height_mm BETWEEN 1 AND 20000),
 pass_lo NUMERIC(3,1) CHECK (pass_lo BETWEEN -60 AND 40),
 pass_hi NUMERIC(3,1) CHECK (pass_hi BETWEEN -60 AND 40),
 temp_set NUMERIC(3,1),
 temp_lo NUMERIC(3,1),
 temp_hi NUMERIC(3,1),
 alarm_lo NUMERIC(3,1),
 alarm_hi NUMERIC(3,1),
 alarm_delay SMALLINT CHECK (alarm_delay BETWEEN 0 AND 1440),
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 update_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 CHECK ((pass_lo IS NULL) = (pass_hi IS NULL) AND pass_lo < pass_hi),
 CHECK (CASE WHEN temp_set IS NULL
  THEN temp_lo IS NULL AND temp_hi IS NULL AND alarm_lo IS NULL AND alarm_hi IS NULL AND alarm_delay IS NULL
  ELSE temp_lo IS NOT NULL AND temp_hi IS NOT NULL AND alarm_delay IS NOT NULL
   AND temp_lo < temp_hi AND temp_set BETWEEN temp_lo AND temp_hi
   AND (alarm_lo IS NULL OR alarm_lo < temp_lo) AND (alarm_hi IS NULL OR alarm_hi > temp_hi) END),
 CHECK (temp_set BETWEEN -60 AND 40 AND temp_lo BETWEEN -60 AND 40 AND temp_hi BETWEEN -60 AND 40
  AND alarm_lo BETWEEN -60 AND 40 AND alarm_hi BETWEEN -60 AND 40)
);
CREATE UNIQUE INDEX idx_equipment_models_name ON equipment_models (lower(name));
CREATE UNIQUE INDEX idx_equipment_models_standard ON equipment_models (type_id) WHERE standard;
CREATE INDEX idx_equipment_models_type ON equipment_models (type_id);
CREATE TRIGGER equipment_models_update_at BEFORE UPDATE ON equipment_models FOR EACH ROW EXECUTE FUNCTION touch_task_update_at();

-- The standard models of the types of the prototype: the size on the plan and the shelves of the type.
INSERT INTO equipment_models (type_id,name,standard,width_mm,depth_mm,shelves)
SELECT t.id,t.name||' — '||s.kind,true,s.w,s.d,s.sh FROM equipment_types t JOIN (VALUES
 ('Холодильный шкаф','стандартный',700,700,5),('Морозильный шкаф','стандартный',700,710,5),('Морозильный ларь','стандартный',1500,650,2),
 ('Витрина холодильная','стандартная',1250,1100,2),('Витрина для икры','стандартная',1050,850,2),('Стеллаж пристенный','стандартный',1000,400,5),
 ('Полка навесная','стандартная',1000,300,1),('Промо-стойка','стандартная',450,350,4)) s(type,kind,w,d,sh) ON s.type=t.name;

-- The models of the prototype.
INSERT INTO equipment_models (type_id,name,manufacturer,doors,shelves,width_mm,depth_mm,height_mm,pass_lo,pass_hi,temp_set,temp_lo,temp_hi,alarm_lo,alarm_hi,alarm_delay)
SELECT t.id,m.name,m.mf,m.doors,m.sh,m.w,m.d,m.h,m.plo,m.phi,m.tset,m.tlo,m.thi,m.alo,m.ahi,m.delay FROM equipment_types t JOIN (VALUES
 ('Морозильный шкаф','Polair DB107-S','Polair',1,6,697,710,2028,-22,-18,NULL,NULL,NULL,NULL,NULL,NULL),
 ('Морозильный шкаф','Polair DB105-S','Polair',1,5,697,620,1960,-22,-18,NULL,NULL,NULL,NULL,NULL,NULL),
 ('Холодильный шкаф','Briskly 11 Bar','Briskly',1,7,700,690,2030,1,10,NULL,NULL,NULL,NULL,NULL,NULL),
 ('Холодильный шкаф','Briskly 8','Briskly',1,6,600,640,1950,1,10,NULL,NULL,NULL,NULL,NULL,NULL),
 ('Морозильный ларь','Снеж МЛГ-500','Снеж',0,2,1500,650,850,-25,-18,NULL,NULL,NULL,NULL,NULL,NULL),
 ('Витрина холодильная','Carboma ВХС-1,2 Арго','Carboma',0,2,1250,1100,1260,0,8,NULL,NULL,NULL,NULL,NULL,NULL),
 ('Витрина для икры','Carboma ВХСр-1,0 Икра','Carboma',0,2,1050,850,1250,-6,6,-3,-5,-1,-7,1,15),
 ('Стеллаж пристенный','Стеллаж «Норма» 1000','',0,5,1000,400,2000,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL),
 ('Полка навесная','Полка навесная 1000','',0,1,1000,300,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL),
 ('Промо-стойка','Стойка прикассовая 4 яруса','',0,4,450,350,1400,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL)
) m(type,name,mf,doors,sh,w,d,h,plo,phi,tset,tlo,thi,alo,ahi,delay) ON m.type=t.name;
