-- A request whose approval the office cancelled in «АРМ товароведа» (manual): back to pending without the discount, it
-- waits for the office — RMS no longer approves it automatically.
ALTER TABLE markdowns ADD COLUMN manual BOOLEAN NOT NULL DEFAULT false;
