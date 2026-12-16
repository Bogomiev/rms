-- The names of the products and the groups without the marks «$» 1C puts before some of them (models.ProductName).
-- archived was read from the name; it stays as it is and RMS sets it from the name 1C sends (models.ProductArchived).
ALTER TABLE products ADD COLUMN archived_by_name BOOLEAN NOT NULL DEFAULT false;
UPDATE products SET archived_by_name = true WHERE archived;
ALTER TABLE products DROP COLUMN archived;
ALTER TABLE products RENAME COLUMN archived_by_name TO archived;
UPDATE products SET name = regexp_replace(name, '^\s*\$+\s*', ''), updated_at = NOW() WHERE name ~ '^\s*\$';
UPDATE product_hierarchy SET name = regexp_replace(name, '^\s*\$+\s*', '') WHERE name ~ '^\s*\$';
