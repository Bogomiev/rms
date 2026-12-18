-- The rules of the groups by the own product hierarchy (product_categories, loaded in the administration) instead of
-- the hierarchy of 1C: a group is a category (grp and subgroup empty), a product group of it (subgroup empty) or a
-- subgroup, kept by the names, so a new load of the file keeps the rules of the groups it still has. The rules of the
-- groups of 1C do not carry over (the names differ; 1C does not link its goods to its groups yet).
DELETE FROM shelf_life_rules WHERE hierarchy_id IS NOT NULL;
ALTER TABLE shelf_life_rules DROP COLUMN hierarchy_id;
ALTER TABLE shelf_life_rules
 ADD COLUMN category TEXT CHECK (char_length(category) BETWEEN 1 AND 100),
 ADD COLUMN grp TEXT CHECK (char_length(grp) <= 100),
 ADD COLUMN subgroup TEXT CHECK (char_length(subgroup) <= 100),
 ADD CHECK ((category IS NULL) <> (product_id IS NULL)),
 ADD CHECK (category IS NULL OR grp IS NOT NULL AND subgroup IS NOT NULL);
CREATE UNIQUE INDEX idx_shelf_life_rules_category ON shelf_life_rules (category, grp, subgroup) WHERE category IS NOT NULL;
