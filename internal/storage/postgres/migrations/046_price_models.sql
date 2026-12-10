-- «АРМ ценообразователя» (pricing): the price types of 1C the stores sell by are the pricing models; 1C does not send
-- their names, the office names them here and marks the flagship store whose prices stand for the model.
CREATE TABLE price_models (
 price_type UUID PRIMARY KEY,
 name TEXT NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 80),
 flagship_store_id UUID REFERENCES stores(id) ON DELETE SET NULL,
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 update_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TRIGGER price_models_update_at BEFORE UPDATE ON price_models FOR EACH ROW EXECUTE FUNCTION touch_task_update_at();

-- The models known now (the price types of 1C), named where some store sells by them; the flagships are left to the office.
INSERT INTO price_models(price_type, name)
SELECT v.price_type, v.name FROM (VALUES
 ('9102e2cb-6edb-11e8-9be0-001dd8b89db0'::uuid, 'Москва'),
 ('e050d38b-2d3e-11ef-8da0-00155d1a6906'::uuid, 'Сочи'),
 ('4941e5ba-b9ab-11e9-80c1-0cc47ae051d5'::uuid, 'Уфа')) AS v(price_type, name)
WHERE EXISTS (SELECT 1 FROM stores s WHERE s.price_type = v.price_type)
ON CONFLICT (price_type) DO NOTHING;

-- «АРМ ценообразователя» is an application of the roles.
ALTER TABLE role_apps DROP CONSTRAINT role_apps_app_check;
ALTER TABLE role_apps ADD CONSTRAINT role_apps_app_check CHECK (app IN ('store','stoppers','territory','equipment','sales-plans','merchandiser','pricing'));
