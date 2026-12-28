-- The barcode of the badge of a user: the pickers of the warehouse are kept here, not in 1C. The device of the warehouse is
-- signed in as one user, a picker comes in on it by the badge. Empty — the user has none.
ALTER TABLE users ADD COLUMN badge TEXT NOT NULL DEFAULT '' CHECK (char_length(badge) <= 64);
CREATE UNIQUE INDEX idx_users_badge ON users (upper(badge)) WHERE badge <> '';
