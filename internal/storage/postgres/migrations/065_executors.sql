-- «Исполнители» of the administration: the people who work in the stores and at the warehouse. A seller comes from 1C with the
-- first scan of the badge (seller_id — the id in 1C, onec_user_id and onec_badge — learnt from its answer) or is made here:
-- then RMS knows the seller by the badge of its own (badge, 77 and 8 digits) as «rms-<id>». A picker of the warehouse comes
-- in by the badge too, a technician has a user with a link and a PIN. blocked — the badge does not work (blocked_on —
-- since when). rule is the schedule: c — two days on, two off from rule_from; wd — Monday to Friday; man — set by hand;
-- shift_from and shift_to are empty while the shift is the hours of the store.
CREATE TABLE executors (
 id BIGSERIAL PRIMARY KEY,
 type TEXT NOT NULL CHECK (type IN ('seller','warehouse','courier','picker','technician')),
 name TEXT NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 200),
 store_id UUID REFERENCES stores(id) ON DELETE SET NULL,
 post TEXT NOT NULL DEFAULT '' CHECK (char_length(post) <= 100),
 tab_no TEXT NOT NULL DEFAULT '' CHECK (char_length(tab_no) <= 20),
 phone TEXT NOT NULL DEFAULT '' CHECK (char_length(phone) <= 40),
 boss_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
 user_id BIGINT UNIQUE REFERENCES users(id) ON DELETE SET NULL,
 seller_id TEXT UNIQUE CHECK (char_length(seller_id) BETWEEN 1 AND 64),
 onec_user_id TEXT NOT NULL DEFAULT '' CHECK (char_length(onec_user_id) <= 100),
 onec_badge TEXT NOT NULL DEFAULT '' CHECK (char_length(onec_badge) <= 64),
 badge TEXT NOT NULL DEFAULT '' CHECK (char_length(badge) <= 64),
 badge_at DATE,
 printed_at DATE,
 blocked BOOLEAN NOT NULL DEFAULT false,
 blocked_on DATE,
 rule TEXT NOT NULL DEFAULT 'man' CHECK (rule IN ('c','wd','man')),
 rule_from DATE,
 shift_from TIME,
 shift_to TIME,
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 CHECK (rule = 'man' OR rule_from IS NOT NULL),
 CHECK ((shift_from IS NULL) = (shift_to IS NULL) AND (shift_from IS NULL OR shift_from < shift_to)),
 CHECK (blocked = (blocked_on IS NOT NULL))
);
CREATE UNIQUE INDEX idx_executors_badge ON executors (upper(badge)) WHERE badge <> '';
CREATE UNIQUE INDEX idx_executors_tab_no ON executors (tab_no) WHERE tab_no <> '';
CREATE INDEX idx_executors_store ON executors (store_id);
CREATE INDEX idx_executors_onec_badge ON executors (upper(onec_badge)) WHERE onec_badge <> '';

-- The sellers seen on the devices of the stores: the last name, the store of the most days.
INSERT INTO executors(type,name,store_id,seller_id)
SELECT 'seller',n.name,s.store_id,n.seller_id FROM (
 SELECT DISTINCT ON (seller_id) seller_id,btrim(seller_name) name FROM (
  SELECT seller_id,seller_name,last_at at FROM seller_activity UNION ALL SELECT seller_id,seller_name,at FROM seller_events) x
 WHERE btrim(seller_name)<>'' ORDER BY seller_id,at DESC) n
CROSS JOIN LATERAL (SELECT store_id FROM (SELECT store_id,day FROM seller_activity WHERE seller_id=n.seller_id
 UNION SELECT store_id,at::date FROM seller_events WHERE seller_id=n.seller_id) d GROUP BY store_id ORDER BY count(*) DESC,max(day) DESC,store_id LIMIT 1) s;

-- The pickers with a badge (it moves here from the user) and the technicians.
INSERT INTO executors(type,name,user_id,badge,badge_at) SELECT 'picker',btrim(name),id,badge,CURRENT_DATE FROM users WHERE badge<>'' AND btrim(name)<>'' ON CONFLICT DO NOTHING;
INSERT INTO executors(type,name,user_id,phone) SELECT 'technician',btrim(u.name),u.id,COALESCE(t.phone,'') FROM users u LEFT JOIN technicians t ON t.user_id=u.id
WHERE btrim(u.name)<>'' AND EXISTS(SELECT 1 FROM position_roles pr JOIN role_apps ra ON ra.role_id=pr.role_id WHERE pr.position_id=u.position AND ra.app='equipment-service') ON CONFLICT DO NOTHING;
