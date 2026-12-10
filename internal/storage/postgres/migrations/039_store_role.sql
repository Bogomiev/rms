-- The roles of the store side become one role «Магазин» (store): a position with any of orders, products, documents,
-- goods-receipts, goods-distribution gets store instead, with the applications those roles opened; the old roles go.
-- The services of a store are an application of the roles now (store): given to the role «Магазин», and in the
-- administration to any role.
INSERT INTO roles(name,title,description)
VALUES ('store','Магазин','Интернет-заказы, товары, документы, приёмка и распределение товара')
ON CONFLICT (name) DO NOTHING;

ALTER TABLE role_apps DROP CONSTRAINT role_apps_app_check;
ALTER TABLE role_apps ADD CONSTRAINT role_apps_app_check CHECK (app IN ('store','stoppers','territory','equipment','sales-plans','merchandiser'));
INSERT INTO role_apps(role_id,app) SELECT id,'store' FROM roles WHERE name='store' ON CONFLICT DO NOTHING;

INSERT INTO position_roles(position_id,role_id)
SELECT DISTINCT pr.position_id,(SELECT id FROM roles WHERE name='store')
FROM position_roles pr JOIN roles r ON r.id=pr.role_id
WHERE r.name IN ('orders','products','documents','goods-receipts','goods-distribution')
ON CONFLICT DO NOTHING;

INSERT INTO role_apps(role_id,app)
SELECT DISTINCT (SELECT id FROM roles WHERE name='store'),a.app
FROM role_apps a JOIN roles r ON r.id=a.role_id
WHERE r.name IN ('orders','products','documents','goods-receipts','goods-distribution')
ON CONFLICT DO NOTHING;

DELETE FROM position_roles WHERE role_id IN
 (SELECT id FROM roles WHERE name IN ('orders','products','documents','goods-receipts','goods-distribution'));
DELETE FROM roles WHERE name IN ('orders','products','documents','goods-receipts','goods-distribution');

-- «Стопперы» are for the marketing: the role manager becomes marketing «Маркетинг» (the same role: its positions and
-- applications stay).
UPDATE roles SET name='marketing', title=CASE WHEN title IN ('','Менеджер') THEN 'Маркетинг' ELSE title END
WHERE name='manager' AND NOT EXISTS (SELECT 1 FROM roles WHERE name='marketing');

-- A position keeps its code (name: RMS knows the admin position by it) and gets a title for people.
ALTER TABLE positions ADD COLUMN title TEXT NOT NULL DEFAULT '' CHECK (char_length(title) <= 100);
UPDATE positions SET title = CASE name
 WHEN 'admin' THEN 'Администратор'
 WHEN 'seller' THEN 'Продавец'
 WHEN 'manager' THEN 'Маркетинг'
 ELSE '' END
WHERE title = '';
