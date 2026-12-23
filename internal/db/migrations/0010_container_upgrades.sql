-- Container upgrades (story 021).
--
-- 1. container_upgrades: one row per upgrade. The step is written before each
--    engine call, so a restart of dctri can roll back an unfinished upgrade.
--    triggered_by_user_id follows the deleted-user rule (design #5). It
--    references scan_jobs: a later rebuild of scan_jobs must rebuild this
--    table too (the pattern of 0009).
-- 2. activity.action gains 'container.upgrade'. SQLite can't change a CHECK,
--    so the table is rebuilt; nothing references it.

CREATE TABLE container_upgrades (
  id                   TEXT    PRIMARY KEY CHECK (length(id) = 36),   -- UUIDv7: sorts by time
  container_name       TEXT    NOT NULL,
  old_container_id     TEXT    NOT NULL,
  new_container_id     TEXT    NOT NULL DEFAULT '',                   -- '' until created
  old_image_ref        TEXT    NOT NULL,
  old_image_id         TEXT    NOT NULL,
  new_image_ref        TEXT    NOT NULL,
  new_image_id         TEXT    NOT NULL,
  status               TEXT    NOT NULL CHECK (status IN ('running', 'succeeded', 'rolled_back', 'rollback_failed')),
  step                 TEXT    NOT NULL CHECK (step IN
                         ('stopping', 'creating', 'starting', 'waiting', 'finishing', 'rolling_back')),
  has_health           INTEGER NOT NULL DEFAULT 0 CHECK (has_health IN (0, 1)),
  ready_within_ms      INTEGER NOT NULL,
  old_kept             INTEGER NOT NULL DEFAULT 0 CHECK (old_kept IN (0, 1)),
  error                TEXT    NOT NULL DEFAULT '',
  rollback_error       TEXT    NOT NULL DEFAULT '',
  log_tail             TEXT    NOT NULL DEFAULT '',
  scan_id              TEXT    REFERENCES scan_jobs (id) ON DELETE SET NULL,
  scan_error           TEXT    NOT NULL DEFAULT '',
  triggered_by_user_id TEXT    REFERENCES users (id) ON DELETE SET NULL,
  started_at           TEXT    NOT NULL,
  finished_at          TEXT
);
CREATE UNIQUE INDEX container_upgrades_one_running
  ON container_upgrades (old_container_id) WHERE status = 'running';

CREATE TABLE activity_new (
  id          TEXT PRIMARY KEY CHECK (length(id) = 36),
  user_id     TEXT REFERENCES users (id) ON DELETE SET NULL,
  username    TEXT NOT NULL,
  action      TEXT NOT NULL CHECK (action IN
                ('container.start', 'container.stop', 'container.restart', 'container.remove', 'image.pull',
                 'container.upgrade')),
  target_id   TEXT NOT NULL,                                 -- container id (the old one for an upgrade), or the pulled image id ('' if none)
  target_name TEXT NOT NULL DEFAULT '',                      -- container name, or the pulled ref
  result      TEXT NOT NULL CHECK (result IN ('ok', 'error')),
  message     TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL
);

INSERT INTO activity_new SELECT id, user_id, username, action, target_id, target_name, result, message, created_at
  FROM activity;
DROP TABLE activity;
ALTER TABLE activity_new RENAME TO activity;
