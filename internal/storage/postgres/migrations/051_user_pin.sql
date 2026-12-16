-- The PIN of a user sealed for the administration to see and hand over (login still checks the bcrypt hash in
-- password); NULL — unknown (set before, or by another signing key): it is set again or regenerated.
ALTER TABLE users ADD COLUMN IF NOT EXISTS pin_secret TEXT;
