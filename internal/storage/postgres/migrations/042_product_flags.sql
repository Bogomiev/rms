-- The flags of the goods of 1C. inactive: the product lies in the group «НЕИСПОЛЬЗУЕМЫЕ» of the product hierarchy of
-- 1C (code 00-00000068) at any depth; RMS marks it again whenever the goods or the hierarchy change. archived: the
-- name of the product starts with $$$ or has $$$$ in it (the way 1C marks the goods out of the assortment).
ALTER TABLE products ADD COLUMN inactive BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE products ADD COLUMN archived BOOLEAN NOT NULL GENERATED ALWAYS AS
 (COALESCE(name, '') ~ '^\s*\$\$\$' OR position('$$$$' IN COALESCE(name, '')) > 0) STORED;

WITH RECURSIVE unused(id) AS (
 SELECT id FROM product_hierarchy WHERE code = '00-00000068'
 UNION SELECT h.id FROM product_hierarchy h JOIN unused u ON h.parent_id = u.id
)
UPDATE products SET inactive = true WHERE parent_id IN (SELECT id FROM unused);
