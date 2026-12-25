-- Scheduled runs (story 023).
--
-- Only a schedule's latest run is kept. Its counts are calculated from the
-- linked scans, so the unused count columns of 0011 go. A later rebuild of
-- scan_jobs must rebuild schedule_run_scans too (the pattern of 0009).

ALTER TABLE schedules DROP COLUMN last_run_succeeded;
ALTER TABLE schedules DROP COLUMN last_run_failed;
ALTER TABLE schedules ADD COLUMN last_run_error TEXT NOT NULL DEFAULT ''
  CHECK (last_run_error IN ('', 'runtime_unavailable', 'list_images', 'internal'));

CREATE TABLE schedule_run_scans (
  id          TEXT PRIMARY KEY CHECK (length(id) = 36),   -- UUIDv7
  schedule_id TEXT NOT NULL REFERENCES schedules (id) ON DELETE CASCADE,
  scan_id     TEXT NOT NULL REFERENCES scan_jobs (id) ON DELETE CASCADE,
  UNIQUE (schedule_id, scan_id)
);
