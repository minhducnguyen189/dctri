-- Failed logins per username (story 003). No foreign key to users: unknown
-- usernames are counted too, so a lockout reveals nothing about which exist.
CREATE TABLE login_failures (
  username_key TEXT NOT NULL, -- lower(trim(username)), at most 64 runes
  failed_at    TEXT NOT NULL
);

CREATE INDEX login_failures_key_time ON login_failures (username_key, failed_at);

CREATE TABLE login_lockouts (
  username_key TEXT PRIMARY KEY,
  locked_until TEXT NOT NULL
);
