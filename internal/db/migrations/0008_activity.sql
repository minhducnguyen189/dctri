-- Activity log (story 019): one row per user action. Story 024 backs it up;
-- nothing reads it yet.
--
-- user_id follows the deleted-user rule (design #5): it is cleared when the
-- user is deleted, and username keeps who it was. Later stories that log new
-- actions widen the action CHECK in their own migration (the pattern of 0007).

CREATE TABLE activity (
  id          TEXT PRIMARY KEY CHECK (length(id) = 36),     -- UUIDv7: sorts by time
  user_id     TEXT REFERENCES users (id) ON DELETE SET NULL,
  username    TEXT NOT NULL,
  action      TEXT NOT NULL CHECK (action IN
                ('container.start', 'container.stop', 'container.restart', 'container.remove')),
  target_id   TEXT NOT NULL,                                 -- full container id
  target_name TEXT NOT NULL DEFAULT '',                      -- '' when the engine never named it
  result      TEXT NOT NULL CHECK (result IN ('ok', 'error')),
  message     TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL                                  -- "2006-01-02T15:04:05.000Z", UTC
);
