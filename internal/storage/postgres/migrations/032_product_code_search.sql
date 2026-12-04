CREATE INDEX IF NOT EXISTS idx_product_code_trgm ON products USING GIN (code public.gin_trgm_ops);
