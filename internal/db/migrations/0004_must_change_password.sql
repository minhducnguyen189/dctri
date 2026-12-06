-- Accounts the admin creates must choose their own password at first sign-in
-- (story 004). The first admin, created at setup, is not flagged.
ALTER TABLE users ADD COLUMN must_change_password INTEGER NOT NULL DEFAULT 0
  CHECK (must_change_password IN (0, 1));
