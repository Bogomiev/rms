ALTER TABLE products ADD COLUMN IF NOT EXISTS marked BOOLEAN NOT NULL DEFAULT false;

CREATE TABLE product_hierarchy (
 id UUID PRIMARY KEY CHECK (id <> '00000000-0000-0000-0000-000000000000'),
 code TEXT NOT NULL,
 name TEXT NOT NULL,
 parent_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
 level INTEGER NOT NULL DEFAULT 1 CHECK (level >= 1),
 marked BOOLEAN NOT NULL DEFAULT false
);

CREATE INDEX idx_product_hierarchy_parent ON product_hierarchy(parent_id, level, id);

-- Keep all dependent rows while the catalog is empty between migration and import.
ALTER TABLE product_barcodes DROP CONSTRAINT product_barcodes_product_id_fkey;
ALTER TABLE return_request_items DROP CONSTRAINT return_request_items_product_id_fkey;
ALTER TABLE markdowns DROP CONSTRAINT markdowns_product_id_fkey;
ALTER TABLE stopper_positions DROP CONSTRAINT stopper_positions_product_id_fkey;
ALTER TABLE product_storage_groups DROP CONSTRAINT product_storage_groups_product_id_fkey;

DELETE FROM products;

ALTER TABLE product_barcodes ADD CONSTRAINT product_barcodes_product_id_fkey
 FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE NOT VALID;
ALTER TABLE return_request_items ADD CONSTRAINT return_request_items_product_id_fkey
 FOREIGN KEY (product_id) REFERENCES products(id) NOT VALID;
ALTER TABLE markdowns ADD CONSTRAINT markdowns_product_id_fkey
 FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE RESTRICT NOT VALID;
ALTER TABLE stopper_positions ADD CONSTRAINT stopper_positions_product_id_fkey
 FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE NOT VALID;
ALTER TABLE product_storage_groups ADD CONSTRAINT product_storage_groups_product_id_fkey
 FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE NOT VALID;
