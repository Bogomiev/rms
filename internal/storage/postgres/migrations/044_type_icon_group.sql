-- The storage group whose icon marks an equipment type on the plan and in the lists (chosen by hand among the groups
-- the type is allowed for); NULL — the group the type is the default type of, else the first group it is allowed for.
ALTER TABLE equipment_types ADD COLUMN icon_group_id SMALLINT REFERENCES storage_groups(id) ON DELETE SET NULL;
