-- The console log of each scan: dctri's steps and Trivy's output, at most the
-- last 64 KB. '' for scans made before this column, and for queued ones. It is
-- the last column, so reading a job doesn't read its log. A later rebuild of
-- scan_jobs must carry it.

ALTER TABLE scan_jobs ADD COLUMN log TEXT NOT NULL DEFAULT '';
