-- Equipment of the stores: a unit of a model in a store. type_id repeats the type of the model, so the code of a
-- unit — the code of its type and its number among the units of the type in the store (e.g. «ХШ-2») — is unique;
-- the pair (model_id,type_id) refers to the model, so a unit cannot change its type, and a model with units cannot
-- move to another type. The number is given once and kept: a deleted unit leaves a gap. shelves overrides the
-- shelves of the model (NULL — as the model); inv_no is the inventory number, place — where it stands in the hall.
ALTER TABLE equipment_models ADD CONSTRAINT equipment_models_id_type UNIQUE (id, type_id);
CREATE TABLE store_equipment (
 id SERIAL PRIMARY KEY,
 store_id UUID NOT NULL REFERENCES stores(id) ON DELETE RESTRICT,
 type_id SMALLINT NOT NULL,
 model_id INT NOT NULL,
 no SMALLINT NOT NULL CHECK (no BETWEEN 1 AND 999),
 shelves SMALLINT CHECK (shelves BETWEEN 1 AND 50),
 inv_no TEXT NOT NULL DEFAULT '' CHECK (char_length(inv_no) <= 40),
 place TEXT NOT NULL DEFAULT '' CHECK (char_length(place) <= 100),
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 update_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 FOREIGN KEY (model_id, type_id) REFERENCES equipment_models(id, type_id) ON DELETE RESTRICT,
 UNIQUE (store_id, type_id, no)
);
CREATE INDEX idx_store_equipment_model ON store_equipment (model_id, type_id);
CREATE TRIGGER store_equipment_update_at BEFORE UPDATE ON store_equipment FOR EACH ROW EXECUTE FUNCTION touch_task_update_at();
