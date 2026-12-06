-- User ids become UUIDv7 strings instead of INTEGER rowids (stories 005+).
-- Rowids are reused after a delete; UUIDs never are, and every later table
-- uses UUID ids too. Existing rows get a v7 UUID whose timestamp is their
-- created_at, so ids still sort by creation. sessions.user_id follows.
--
-- SQLite can't change a column's type, so both tables are rebuilt. Order
-- matters with foreign_keys on: the old sessions table is dropped before the
-- old users table, so the ON DELETE CASCADE never fires.

CREATE TEMP TABLE user_id_map (old_id INTEGER PRIMARY KEY, new_id TEXT NOT NULL UNIQUE);

INSERT INTO user_id_map (old_id, new_id)
SELECT id,
       substr(ts, 1, 8) || '-' || substr(ts, 9, 4) || '-7' || substr(lower(hex(randomblob(2))), 2, 3) || '-' ||
       substr('89ab', 1 + abs(random() % 4), 1) || substr(lower(hex(randomblob(2))), 2, 3) || '-' ||
       lower(hex(randomblob(6)))
FROM (SELECT id, printf('%012x', CAST(round((julianday(created_at) - 2440587.5) * 86400000) AS INTEGER)) AS ts FROM users);

CREATE TABLE users_new (
  id                   TEXT    PRIMARY KEY CHECK (length(id) = 36),
  username             TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  password_hash        TEXT    NOT NULL,
  is_admin             INTEGER NOT NULL DEFAULT 0 CHECK (is_admin IN (0, 1)),
  must_change_password INTEGER NOT NULL DEFAULT 0 CHECK (must_change_password IN (0, 1)),
  created_at           TEXT    NOT NULL
);

INSERT INTO users_new (id, username, password_hash, is_admin, must_change_password, created_at)
SELECT m.new_id, u.username, u.password_hash, u.is_admin, u.must_change_password, u.created_at
FROM users u JOIN user_id_map m ON m.old_id = u.id;

CREATE TABLE sessions_new (
  token_hash   BLOB PRIMARY KEY, -- sha256 of the cookie token; the token itself is never stored
  user_id      TEXT NOT NULL REFERENCES users_new (id) ON DELETE CASCADE,
  created_at   TEXT NOT NULL,
  last_seen_at TEXT NOT NULL,
  expires_at   TEXT NOT NULL
);

INSERT INTO sessions_new (token_hash, user_id, created_at, last_seen_at, expires_at)
SELECT s.token_hash, m.new_id, s.created_at, s.last_seen_at, s.expires_at
FROM sessions s JOIN user_id_map m ON m.old_id = s.user_id;

DROP TABLE sessions;
DROP TABLE users;
DROP TABLE user_id_map;

-- Renaming users_new also rewrites sessions_new's REFERENCES to "users".
ALTER TABLE users_new RENAME TO users;
ALTER TABLE sessions_new RENAME TO sessions;

-- At most one admin, enforced by the schema (the epic has a single admin).
CREATE UNIQUE INDEX users_one_admin ON users (is_admin) WHERE is_admin = 1;
CREATE INDEX sessions_user_id ON sessions (user_id);
CREATE INDEX sessions_expires_at ON sessions (expires_at);
