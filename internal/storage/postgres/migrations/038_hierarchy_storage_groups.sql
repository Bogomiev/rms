-- The storage group by the product hierarchy of 1C: a node of the hierarchy gets the storage group its products take
-- by default (the nearest node above with one gives it to the nodes below). A product takes its own group first.
CREATE TABLE hierarchy_storage_groups (
 hierarchy_id UUID PRIMARY KEY REFERENCES product_hierarchy(id) ON DELETE CASCADE,
 storage_group_id SMALLINT NOT NULL REFERENCES storage_groups(id) ON DELETE CASCADE,
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 update_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_hierarchy_storage_groups_group ON hierarchy_storage_groups (storage_group_id);
CREATE TRIGGER hierarchy_storage_groups_update_at BEFORE UPDATE ON hierarchy_storage_groups FOR EACH ROW EXECUTE FUNCTION touch_task_update_at();

-- The group of a product set by hand: a group, or none (NULL) — no group whatever the hierarchy gives; no row — the
-- group of the hierarchy.
ALTER TABLE product_storage_groups ALTER COLUMN storage_group_id DROP NOT NULL;
