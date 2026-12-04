CREATE INDEX IF NOT EXISTS idx_products_search_vector
 ON products USING GIN (to_tsvector('simple', code || ' ' || name));

CREATE INDEX IF NOT EXISTS idx_product_barcodes_search_vector
 ON product_barcodes USING GIN (to_tsvector('simple', barcode));
