-- Candidate-tag evaluations (story 017).
--
-- 1. scan_jobs.trigger gains 'candidate': the scans an evaluation runs. SQLite
--    can't change a CHECK, so scan_jobs and scan_vulnerabilities are rebuilt
--    (the pattern of 0005). Order matters with foreign_keys on: the old
--    scan_vulnerabilities is dropped before the old scan_jobs, so the
--    ON DELETE CASCADE never fires.
-- 2. candidate_evaluations: one row per evaluation of a candidate tag against
--    a current image. It is also the evaluator's queue (oldest id first).

CREATE TABLE scan_jobs_new (
  id                   TEXT    PRIMARY KEY CHECK (length(id) = 36),
  image_id             TEXT    NOT NULL CHECK (image_id LIKE 'sha256:%'),
  image_ref            TEXT    NOT NULL,
  status               TEXT    NOT NULL CHECK (status IN ('queued', 'running', 'succeeded', 'failed')),
  trigger              TEXT    NOT NULL CHECK (trigger IN ('user', 'schedule', 'upgrade', 'candidate')),
  triggered_by_user_id TEXT    REFERENCES users (id) ON DELETE SET NULL,
  queued_at            TEXT    NOT NULL,
  started_at           TEXT,
  finished_at          TEXT,
  error                TEXT    NOT NULL DEFAULT '',
  trivy_version        TEXT    NOT NULL DEFAULT '',
  db_version           INTEGER NOT NULL DEFAULT 0,
  db_updated_at        TEXT
);

INSERT INTO scan_jobs_new SELECT id, image_id, image_ref, status, trigger, triggered_by_user_id, queued_at,
  started_at, finished_at, error, trivy_version, db_version, db_updated_at FROM scan_jobs;

CREATE TABLE scan_vulnerabilities_new (
  id                TEXT PRIMARY KEY CHECK (length(id) = 36),
  scan_id           TEXT NOT NULL REFERENCES scan_jobs_new (id) ON DELETE CASCADE,
  target            TEXT NOT NULL,
  vulnerability_id  TEXT NOT NULL,
  pkg_name          TEXT NOT NULL,
  installed_version TEXT NOT NULL,
  fixed_version     TEXT NOT NULL DEFAULT '',
  severity          TEXT NOT NULL CHECK (severity IN ('CRITICAL', 'HIGH', 'MEDIUM', 'LOW', 'UNKNOWN')),
  title             TEXT NOT NULL DEFAULT '',
  primary_url       TEXT NOT NULL DEFAULT ''
);

INSERT INTO scan_vulnerabilities_new SELECT id, scan_id, target, vulnerability_id, pkg_name, installed_version,
  fixed_version, severity, title, primary_url FROM scan_vulnerabilities;

DROP TABLE scan_vulnerabilities;
DROP TABLE scan_jobs;
ALTER TABLE scan_jobs_new RENAME TO scan_jobs;
ALTER TABLE scan_vulnerabilities_new RENAME TO scan_vulnerabilities;

CREATE UNIQUE INDEX scan_jobs_one_active ON scan_jobs (image_id) WHERE status IN ('queued', 'running');
CREATE INDEX scan_jobs_status ON scan_jobs (status, id);
CREATE INDEX scan_jobs_image ON scan_jobs (image_id, finished_at);
CREATE INDEX scan_vulnerabilities_scan ON scan_vulnerabilities (scan_id, severity);

CREATE TABLE candidate_evaluations (
  id                   TEXT    PRIMARY KEY CHECK (length(id) = 36),
  image_id             TEXT    NOT NULL CHECK (image_id LIKE 'sha256:%'), -- the current image
  repository           TEXT    NOT NULL,                                  -- "nginx", "ghcr.io/owner/name"
  current_tag          TEXT    NOT NULL,
  candidate_tag        TEXT    NOT NULL,
  status               TEXT    NOT NULL CHECK (status IN ('queued', 'running', 'succeeded', 'failed')),
  step                 TEXT    NOT NULL DEFAULT '' CHECK (step IN ('', 'current_scan', 'pull', 'candidate_scan')),
  current_scan_id      TEXT    REFERENCES scan_jobs (id) ON DELETE SET NULL,
  current_scan_reused  INTEGER NOT NULL DEFAULT 0 CHECK (current_scan_reused IN (0, 1)),
  candidate_scan_id    TEXT    REFERENCES scan_jobs (id) ON DELETE SET NULL,
  candidate_image_id   TEXT,
  pulled_size          INTEGER NOT NULL DEFAULT 0,
  downloaded           INTEGER NOT NULL DEFAULT 0 CHECK (downloaded IN (0, 1)),
  error_code           TEXT    NOT NULL DEFAULT '',
  error                TEXT    NOT NULL DEFAULT '',
  triggered_by_user_id TEXT    REFERENCES users (id) ON DELETE SET NULL,
  queued_at            TEXT    NOT NULL,
  started_at           TEXT,
  finished_at          TEXT
);

-- One queued or running evaluation per (current image, candidate tag).
CREATE UNIQUE INDEX candidate_evaluations_one_active
  ON candidate_evaluations (image_id, candidate_tag) WHERE status IN ('queued', 'running');
-- Evaluator claim.
CREATE INDEX candidate_evaluations_status ON candidate_evaluations (status, id);
-- Upgrade tab list (newest per tag).
CREATE INDEX candidate_evaluations_image ON candidate_evaluations (image_id, candidate_tag, id);
