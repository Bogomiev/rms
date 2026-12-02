-- The class of an equipment type (kind): trade (торговое, для хранения товара), it (ИТ-оборудование), furniture
-- (мебель), engineering (инженерное оборудование) or other (прочее). Only trade equipment holds products: it has
-- the temperature mode (class) and storage groups; the other kinds have no temperature mode. The types so far are
-- all trade equipment.
ALTER TABLE equipment_types ADD COLUMN kind TEXT NOT NULL DEFAULT 'trade' CHECK (kind IN ('trade','it','furniture','engineering','other'));
ALTER TABLE equipment_types ADD CONSTRAINT equipment_types_kind_mode CHECK (kind = 'trade' OR class = 'none');

-- The equipment types allowed for a storage group, set by hand (the products of the group may be kept on them).
-- A type that does not suit the conditions of the group by its temperature mode may still be allowed: the page marks
-- it. Only trade types; the default type of a group is always one of its allowed types. Filled from the temperature
-- compatibility used so far and the defaults of the groups.
CREATE TABLE equipment_type_groups (
 group_id SMALLINT NOT NULL REFERENCES storage_groups(id) ON DELETE CASCADE,
 type_id SMALLINT NOT NULL REFERENCES equipment_types(id) ON DELETE CASCADE,
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 PRIMARY KEY (group_id, type_id)
);
CREATE INDEX idx_equipment_type_groups_type ON equipment_type_groups (type_id);
INSERT INTO equipment_type_groups (group_id, type_id)
 SELECT g.id, t.id FROM storage_groups g, equipment_types t
 WHERE CASE WHEN g.temp_min IS NULL THEN t.class = 'none' ELSE t.class <> 'none' AND t.temp_lo >= g.temp_min AND t.temp_hi <= g.temp_max END;
INSERT INTO equipment_type_groups (group_id, type_id)
 SELECT id, default_type_id FROM storage_groups WHERE default_type_id IS NOT NULL ON CONFLICT DO NOTHING;

-- The name of a unit of equipment in a store (empty — the name of its model).
ALTER TABLE store_equipment ADD COLUMN name TEXT NOT NULL DEFAULT '' CHECK (char_length(name) <= 80);
