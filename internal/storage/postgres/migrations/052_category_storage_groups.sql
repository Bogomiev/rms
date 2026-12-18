-- The storage group by the own product hierarchy (product_categories, loaded in the administration from a file of
-- Excel): a node — a category (grp and subgroup empty), a product group of it (subgroup empty) or a subgroup — gives
-- its products the storage group by default; the nearest node above with one gives it to the nodes below. Kept by the
-- names, so a new load of the file keeps the groups of the nodes it still has.
CREATE TABLE category_storage_groups (
 category TEXT NOT NULL CHECK (char_length(category) BETWEEN 1 AND 100),
 grp TEXT NOT NULL DEFAULT '' CHECK (char_length(grp) <= 100),
 subgroup TEXT NOT NULL DEFAULT '' CHECK (char_length(subgroup) <= 100),
 storage_group_id SMALLINT NOT NULL REFERENCES storage_groups(id) ON DELETE CASCADE,
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 update_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 PRIMARY KEY (category, grp, subgroup)
);
CREATE INDEX idx_category_storage_groups_group ON category_storage_groups (storage_group_id);
CREATE TRIGGER category_storage_groups_update_at BEFORE UPDATE ON category_storage_groups FOR EACH ROW EXECUTE FUNCTION touch_task_update_at();
