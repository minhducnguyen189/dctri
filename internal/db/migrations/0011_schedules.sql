-- Scan schedules (story 022).
--
-- 1. schedules: when to scan, and what. The next run is calculated, never
--    stored. The last_run_* columns are written by story 023.
-- 2. schedule_repositories: the repositories of a schedule with scope
--    'selected'.
-- 3. scan_jobs gains schedule_id and schedule_name. The name is copied when
--    the scan is queued, so history still shows it once the schedule is
--    deleted. A later rebuild of scan_jobs must carry both columns.

CREATE TABLE schedules (
  id                 TEXT    PRIMARY KEY CHECK (length(id) = 36),   -- UUIDv7
  name               TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  frequency          TEXT    NOT NULL CHECK (frequency IN ('daily', 'weekly', 'cron')),
  time_of_day        TEXT    NOT NULL DEFAULT '',                   -- "02:00", server timezone
  weekday            INTEGER CHECK (weekday BETWEEN 0 AND 6),       -- 0 = Sunday
  cron_expr          TEXT    NOT NULL DEFAULT '',
  scope              TEXT    NOT NULL CHECK (scope IN ('all', 'selected')),
  enabled            INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  last_run_at        TEXT,
  last_run_succeeded INTEGER NOT NULL DEFAULT 0,
  last_run_failed    INTEGER NOT NULL DEFAULT 0,
  created_at         TEXT    NOT NULL,
  updated_at         TEXT    NOT NULL,
  CHECK ((frequency = 'daily'  AND time_of_day <> '' AND weekday IS NULL     AND cron_expr = '')
      OR (frequency = 'weekly' AND time_of_day <> '' AND weekday IS NOT NULL AND cron_expr = '')
      OR (frequency = 'cron'   AND time_of_day = ''  AND weekday IS NULL     AND cron_expr <> ''))
);

CREATE TABLE schedule_repositories (
  id          TEXT PRIMARY KEY CHECK (length(id) = 36),             -- UUIDv7
  schedule_id TEXT NOT NULL REFERENCES schedules (id) ON DELETE CASCADE,
  repository  TEXT NOT NULL,                                        -- "nginx", "ghcr.io/org/app"
  UNIQUE (schedule_id, repository)
);

ALTER TABLE scan_jobs ADD COLUMN schedule_id TEXT REFERENCES schedules (id) ON DELETE SET NULL;
ALTER TABLE scan_jobs ADD COLUMN schedule_name TEXT NOT NULL DEFAULT '';
CREATE INDEX scan_jobs_schedule ON scan_jobs (schedule_id);
