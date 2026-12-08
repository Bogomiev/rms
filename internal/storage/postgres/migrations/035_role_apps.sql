-- The roles of the administration: a role keeps its code (name — the code the site and RMS know it by) and gets a
-- title and a description; a role gives access to applications (role_apps), a user gets the applications of the roles
-- of the position. The administration itself stays for the admins (is_admin), it is not given by a role.
ALTER TABLE roles
 ADD COLUMN title TEXT NOT NULL DEFAULT '' CHECK (char_length(title) <= 100),
 ADD COLUMN description TEXT NOT NULL DEFAULT '' CHECK (char_length(description) <= 500);

UPDATE roles SET title = CASE name
 WHEN 'admin' THEN 'Администратор'
 WHEN 'orders' THEN 'Интернет-заказы'
 WHEN 'products' THEN 'Товары'
 WHEN 'documents' THEN 'Документы'
 WHEN 'goods-receipts' THEN 'Приёмка товара'
 WHEN 'goods-distribution' THEN 'Распределение товара'
 WHEN 'cash-collection' THEN 'Инкассация'
 WHEN 'manager' THEN 'Менеджер'
 ELSE title END
WHERE title = '';

-- The applications: stoppers «Стопперы», territory «АРМ ТУ», equipment «Оборудование», sales-plans «Планы продаж».
CREATE TABLE role_apps (
 role_id BIGINT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
 app TEXT NOT NULL CHECK (app IN ('stoppers','territory','equipment','sales-plans')),
 PRIMARY KEY (role_id, app)
);

-- As before: the manager role opens «Стопперы»; the other applications were for the admins only.
INSERT INTO role_apps(role_id, app) SELECT id, 'stoppers' FROM roles WHERE name = 'manager' ON CONFLICT DO NOTHING;
