-- The own product hierarchy (a file of Excel loaded in the administration, besides the hierarchy of 1C):
-- the code of a product of 1C → its category, group and subgroup (the group and the subgroup may be empty). Every load
-- replaces the whole hierarchy; loaded_at and file are the time and the name of the file of the load.
CREATE TABLE product_categories (
 code TEXT PRIMARY KEY CHECK (char_length(code) BETWEEN 1 AND 50),
 category TEXT NOT NULL CHECK (char_length(category) BETWEEN 1 AND 100),
 grp TEXT NOT NULL DEFAULT '' CHECK (char_length(grp) <= 100),
 subgroup TEXT NOT NULL DEFAULT '' CHECK (char_length(subgroup) <= 100),
 loaded_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 file TEXT NOT NULL DEFAULT '' CHECK (char_length(file) <= 200)
);
