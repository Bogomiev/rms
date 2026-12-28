-- The plan of the hall of a store («Оборудование» → «Планировка»). The hall is a rectangle, centimetres: hall_door — the
-- middle of the entrance in the lower wall from the left corner; NULL — not drawn yet. layout_status: dev — being drawn,
-- review — to be approved, ok — approved. A unit on the plan: the upper left corner of its place (the hall's upper left
-- corner is 0,0) and where its front looks: 0 — down, 90 — left, 180 — up, 270 — right; NULL — not on the plan.
ALTER TABLE stores
 ADD COLUMN hall_width SMALLINT CHECK (hall_width BETWEEN 200 AND 6000),
 ADD COLUMN hall_depth SMALLINT CHECK (hall_depth BETWEEN 200 AND 6000),
 ADD COLUMN hall_door SMALLINT CHECK (hall_door > 0),
 ADD COLUMN layout_status TEXT NOT NULL DEFAULT 'dev' CHECK (layout_status IN ('dev','review','ok')),
 ADD CONSTRAINT stores_hall_check CHECK (num_nulls(hall_width,hall_depth,hall_door) IN (0,3) AND (hall_door IS NULL OR hall_door < hall_width));
ALTER TABLE store_equipment
 ADD COLUMN plan_x SMALLINT CHECK (plan_x BETWEEN 0 AND 6000),
 ADD COLUMN plan_y SMALLINT CHECK (plan_y BETWEEN 0 AND 6000),
 ADD COLUMN plan_rot SMALLINT CHECK (plan_rot IN (0,90,180,270)),
 ADD CONSTRAINT store_equipment_plan_check CHECK (num_nulls(plan_x,plan_y,plan_rot) IN (0,3));
