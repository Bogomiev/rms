-- Storage groups: the conditions a product must be kept in. temp_min/temp_max is the allowed temperature
-- range in °C; both NULL is a group without cooling (dry shelf). icon is a key of the icon set of the
-- management page. Equipment types (and the default type of a group) come later.
CREATE TABLE storage_groups (
 id SMALLSERIAL PRIMARY KEY,
 name TEXT NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 60),
 note TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
 icon TEXT NOT NULL DEFAULT 'drop' CHECK (icon IN ('caviar','can','snow','fish','bag','drop','therm','shrimp')),
 temp_min NUMERIC(3,1) CHECK (temp_min BETWEEN -60 AND 40),
 temp_max NUMERIC(3,1) CHECK (temp_max BETWEEN -60 AND 40),
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 update_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 CHECK ((temp_min IS NULL) = (temp_max IS NULL) AND temp_min <= temp_max)
);
CREATE UNIQUE INDEX idx_storage_groups_name ON storage_groups (lower(name));
CREATE TRIGGER storage_groups_update_at BEFORE UPDATE ON storage_groups FOR EACH ROW EXECUTE FUNCTION touch_task_update_at();
-- The groups of the equipment prototype.
INSERT INTO storage_groups (name,note,icon,temp_min,temp_max) VALUES
 ('Икра','Икра лососёвая и осетровая, охлаждённая','caviar',-6,0),
 ('Охлаждённая гастрономия','Консервы печени трески, мясо краба, раки в рассоле','can',0,6),
 ('Заморозка','Креветки, лангустины, икра морского ежа','snow',-25,-18),
 ('Рыба копчёная и солёная','Горячее и холодное копчение, слабосолёная рыба, сельдь','fish',-2,4),
 ('Сухая полка','Бакалея, снеки, чай и кофе','bag',NULL,NULL);
-- The storage group set for a product by hand. A product without a row has no group (later: the group of
-- its place in the 1C product hierarchy). Deleting a group leaves its products without a group.
CREATE TABLE product_storage_groups (
 product_id UUID PRIMARY KEY REFERENCES products(id) ON DELETE CASCADE,
 storage_group_id SMALLINT NOT NULL REFERENCES storage_groups(id) ON DELETE CASCADE,
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 update_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_product_storage_groups_group ON product_storage_groups (storage_group_id);
CREATE TRIGGER product_storage_groups_update_at BEFORE UPDATE ON product_storage_groups FOR EACH ROW EXECUTE FUNCTION touch_task_update_at();
