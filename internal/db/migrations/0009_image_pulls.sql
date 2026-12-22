-- Image pulls (story 020).
--
-- 1. scan_jobs.trigger gains 'pull': the scan queued after a pull.
-- 2. activity.action gains 'image.pull'; target_id is now a container id or,
--    for a pull, the pulled image id ('' when the pull failed).
--
-- SQLite can't change a CHECK, so the tables are rebuilt (the pattern of
-- 0007). candidate_evaluations references scan_jobs with ON DELETE SET NULL,
-- and foreign_keys is on: dropping the old scan_jobs while
-- candidate_evaluations still pointed at it would null every evaluation's
-- scan links. So candidate_evaluations is rebuilt too, every new table
-- references scan_jobs_new, and the old children are dropped before the old
-- scan_jobs. The renames then update the references by name.

CREATE TABLE scan_jobs_new (
  id                   TEXT    PRIMARY KEY CHECK (length(id) = 36),
  image_id             TEXT    NOT NULL CHECK (image_id LIKE 'sha256:%'),
  image_ref            TEXT    NOT NULL,
  status               TEXT    NOT NULL CHECK (status IN ('queued', 'running', 'succeeded', 'failed')),
  trigger              TEXT    NOT NULL CHECK (trigger IN ('user', 'schedule', 'upgrade', 'candidate', 'pull')),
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

CREATE TABLE candidate_evaluations_new (
  id                   TEXT    PRIMARY KEY CHECK (length(id) = 36),
  image_id             TEXT    NOT NULL CHECK (image_id LIKE 'sha256:%'),
  repository           TEXT    NOT NULL,
  current_tag          TEXT    NOT NULL,
  candidate_tag        TEXT    NOT NULL,
  status               TEXT    NOT NULL CHECK (status IN ('queued', 'running', 'succeeded', 'failed')),
  step                 TEXT    NOT NULL DEFAULT '' CHECK (step IN ('', 'current_scan', 'pull', 'candidate_scan')),
  current_scan_id      TEXT    REFERENCES scan_jobs_new (id) ON DELETE SET NULL,
  current_scan_reused  INTEGER NOT NULL DEFAULT 0 CHECK (current_scan_reused IN (0, 1)),
  candidate_scan_id    TEXT    REFERENCES scan_jobs_new (id) ON DELETE SET NULL,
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

INSERT INTO candidate_evaluations_new SELECT id, image_id, repository, current_tag, candidate_tag, status, step,
  current_scan_id, current_scan_reused, candidate_scan_id, candidate_image_id, pulled_size, downloaded,
  error_code, error, triggered_by_user_id, queued_at, started_at, finished_at FROM candidate_evaluations;

-- Children first, so dropping scan_jobs fires no cascade or SET NULL.
DROP TABLE candidate_evaluations;
DROP TABLE scan_vulnerabilities;
DROP TABLE scan_jobs;
ALTER TABLE scan_jobs_new RENAME TO scan_jobs;
ALTER TABLE scan_vulnerabilities_new RENAME TO scan_vulnerabilities;
ALTER TABLE candidate_evaluations_new RENAME TO candidate_evaluations;

CREATE UNIQUE INDEX scan_jobs_one_active ON scan_jobs (image_id) WHERE status IN ('queued', 'running');
CREATE INDEX scan_jobs_status ON scan_jobs (status, id);
CREATE INDEX scan_jobs_image ON scan_jobs (image_id, finished_at);
CREATE INDEX scan_vulnerabilities_scan ON scan_vulnerabilities (scan_id, severity);
CREATE UNIQUE INDEX candidate_evaluations_one_active
  ON candidate_evaluations (image_id, candidate_tag) WHERE status IN ('queued', 'running');
CREATE INDEX candidate_evaluations_status ON candidate_evaluations (status, id);
CREATE INDEX candidate_evaluations_image ON candidate_evaluations (image_id, candidate_tag, id);

CREATE TABLE activity_new (
  id          TEXT PRIMARY KEY CHECK (length(id) = 36),
  user_id     TEXT REFERENCES users (id) ON DELETE SET NULL,
  username    TEXT NOT NULL,
  action      TEXT NOT NULL CHECK (action IN
                ('container.start', 'container.stop', 'container.restart', 'container.remove', 'image.pull')),
  target_id   TEXT NOT NULL,                                 -- container id, or the pulled image id ('' if none)
  target_name TEXT NOT NULL DEFAULT '',                      -- container name, or the pulled ref
  result      TEXT NOT NULL CHECK (result IN ('ok', 'error')),
  message     TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL
);

INSERT INTO activity_new SELECT id, user_id, username, action, target_id, target_name, result, message, created_at
  FROM activity;
DROP TABLE activity;
ALTER TABLE activity_new RENAME TO activity;
