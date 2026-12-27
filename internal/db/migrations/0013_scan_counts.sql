-- Severity counts per scan, so lists don't count the findings of every scan
-- again each time (the Images page polls them every 2 seconds).
-- A finding in several targets counts once, as on the result page. The counts
-- are written with the findings and never change afterwards. A later rebuild
-- of scan_jobs must carry these columns.

ALTER TABLE scan_jobs ADD COLUMN critical_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE scan_jobs ADD COLUMN high_count     INTEGER NOT NULL DEFAULT 0;
ALTER TABLE scan_jobs ADD COLUMN medium_count   INTEGER NOT NULL DEFAULT 0;
ALTER TABLE scan_jobs ADD COLUMN low_count      INTEGER NOT NULL DEFAULT 0;
ALTER TABLE scan_jobs ADD COLUMN unknown_count  INTEGER NOT NULL DEFAULT 0;

UPDATE scan_jobs SET
  critical_count = c.critical, high_count = c.high, medium_count = c.medium,
  low_count = c.low, unknown_count = c.unknown
FROM (
  SELECT scan_id,
    sum(severity = 'CRITICAL') AS critical, sum(severity = 'HIGH') AS high,
    sum(severity = 'MEDIUM') AS medium, sum(severity = 'LOW') AS low,
    sum(severity NOT IN ('CRITICAL', 'HIGH', 'MEDIUM', 'LOW')) AS unknown
  FROM (SELECT DISTINCT scan_id, severity, vulnerability_id, pkg_name, installed_version
        FROM scan_vulnerabilities)
  GROUP BY scan_id
) AS c
WHERE scan_jobs.id = c.scan_id AND scan_jobs.status = 'succeeded';
