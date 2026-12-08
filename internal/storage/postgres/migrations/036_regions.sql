-- The regions of the stores become a directory of the administration (added and renamed there; a region with stores
-- is not deleted). A store links to its region instead of keeping its name.
CREATE TABLE regions (
 id BIGSERIAL PRIMARY KEY,
 name TEXT NOT NULL UNIQUE CHECK (char_length(btrim(name)) BETWEEN 1 AND 100),
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT INTO regions(name) VALUES ('Москва'), ('Сочи'), ('Уфа');

-- The regions of the fixed list given before: the Moscow region goes to Москва, the Krasnodar territory to Сочи, any
-- other one becomes a region of its own (nothing given is lost).
UPDATE stores SET region = CASE btrim(region) WHEN 'Московская область' THEN 'Москва' WHEN 'Краснодарский край' THEN 'Сочи' ELSE btrim(region) END
 WHERE btrim(region) <> '';
INSERT INTO regions(name) SELECT DISTINCT region FROM stores WHERE region <> '' ON CONFLICT (name) DO NOTHING;

ALTER TABLE stores ADD COLUMN region_id BIGINT REFERENCES regions(id) ON DELETE RESTRICT;
UPDATE stores s SET region_id = r.id FROM regions r WHERE r.name = s.region;
ALTER TABLE stores DROP COLUMN region;
