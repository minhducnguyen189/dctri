-- Updating dctri itself: activity.action gains 'dctri.update' (target_id is
-- the replaced container). SQLite can't change a CHECK, so the table is
-- rebuilt; nothing references it. The update's own state is a file in the data
-- directory, because the database is replaced when an update is rolled back.

CREATE TABLE activity_new (
  id          TEXT PRIMARY KEY CHECK (length(id) = 36),
  user_id     TEXT REFERENCES users (id) ON DELETE SET NULL,
  username    TEXT NOT NULL,
  action      TEXT NOT NULL CHECK (action IN
                ('container.start', 'container.stop', 'container.restart', 'container.remove', 'image.pull',
                 'container.upgrade', 'image.remove', 'image.prune', 'dctri.update')),
  target_id   TEXT NOT NULL,                                 -- container id, or image id ('' if none)
  target_name TEXT NOT NULL DEFAULT '',                      -- container name, or image ref
  result      TEXT NOT NULL CHECK (result IN ('ok', 'error')),
  message     TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL
);

INSERT INTO activity_new SELECT id, user_id, username, action, target_id, target_name, result, message, created_at
  FROM activity;
DROP TABLE activity;
ALTER TABLE activity_new RENAME TO activity;
