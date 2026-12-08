ALTER TABLE product_hierarchy
 DROP CONSTRAINT product_hierarchy_level_check,
 ADD CONSTRAINT product_hierarchy_level_check CHECK (level >= 0);
