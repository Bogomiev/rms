-- The names of the products and the groups without the marks «*» 1C puts before some of them, alone or mixed with «$»
-- (models.ProductName; «$» alone was dropped by 049). The marks inside a name (sizes like 260*177) stay.
UPDATE products SET name = regexp_replace(name, '^[\s$*]+', ''), updated_at = NOW() WHERE name ~ '^\s*[$*]';
UPDATE product_hierarchy SET name = regexp_replace(name, '^[\s$*]+', '') WHERE name ~ '^\s*[$*]';
