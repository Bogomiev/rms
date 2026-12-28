-- A testing store («Администрирование» → «Магазины»): its site shows what is still hidden from the other stores. The
-- temperatures checked by it are marked: the network is not taken as begun by them, so nobody else is late.
ALTER TABLE stores ADD COLUMN testing BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE temperature_checks ADD COLUMN testing BOOLEAN NOT NULL DEFAULT false;
