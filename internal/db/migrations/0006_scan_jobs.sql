-- Trivy scan jobs and their vulnerabilities (story 010).
--
-- scan_jobs is also the queue: the worker claims the queued row with the
-- smallest id. Ids are UUIDv7, so that is the oldest. Times use the same
-- fixed-width UTC layout as users and sessions.
--
-- trigger and triggered_by_user_id follow the deleted-user rule (design #5).
-- schedule_id is added by story 022 together with its schedules table.

CREATE TABLE scan_jobs (
  id                   TEXT    PRIMARY KEY CHECK (length(id) = 36),
  image_id             TEXT    NOT NULL CHECK (image_id LIKE 'sha256:%'),
  image_ref            TEXT    NOT NULL,          -- "nginx:1.27"; '' when the image is untagged
  status               TEXT    NOT NULL CHECK (status IN ('queued', 'running', 'succeeded', 'failed')),
  trigger              TEXT    NOT NULL CHECK (trigger IN ('user', 'schedule', 'upgrade')),
  triggered_by_user_id TEXT    REFERENCES users (id) ON DELETE SET NULL,
  queued_at            TEXT    NOT NULL,
  started_at           TEXT,
  finished_at          TEXT,                      -- the scan timestamp
  error                TEXT    NOT NULL DEFAULT '',
  trivy_version        TEXT    NOT NULL DEFAULT '',
  db_version           INTEGER NOT NULL DEFAULT 0,
  db_updated_at        TEXT
);

-- At most one queued or running job per image.
CREATE UNIQUE INDEX scan_jobs_one_active ON scan_jobs (image_id) WHERE status IN ('queued', 'running');
-- Worker claim and the queue screen (story 011).
CREATE INDEX scan_jobs_status ON scan_jobs (status, id);
-- Per-image history (story 014) and latest scan per image (story 013).
CREATE INDEX scan_jobs_image ON scan_jobs (image_id, finished_at);

CREATE TABLE scan_vulnerabilities (
  id                TEXT PRIMARY KEY CHECK (length(id) = 36),
  scan_id           TEXT NOT NULL REFERENCES scan_jobs (id) ON DELETE CASCADE,
  target            TEXT NOT NULL,              -- Trivy Results[].Target
  vulnerability_id  TEXT NOT NULL,              -- "CVE-2024-9143", "GHSA-…", "DLA-…"
  pkg_name          TEXT NOT NULL,
  installed_version TEXT NOT NULL,
  fixed_version     TEXT NOT NULL DEFAULT '',   -- '' = no fix available
  severity          TEXT NOT NULL CHECK (severity IN ('CRITICAL', 'HIGH', 'MEDIUM', 'LOW', 'UNKNOWN')),
  title             TEXT NOT NULL DEFAULT '',
  primary_url       TEXT NOT NULL DEFAULT ''
);

CREATE INDEX scan_vulnerabilities_scan ON scan_vulnerabilities (scan_id, severity);
