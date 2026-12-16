/** POST/GET /api/scans and GET /api/scans/latest (internal/httpapi/scans.go). */
export const SCANS_URL = '/api/scans';
export const SCANS_LATEST_URL = '/api/scans/latest';

/** GET /api/scans/{id}: one scan and its findings. */
export function scanUrl(id: string): string {
  return `${SCANS_URL}/${encodeURIComponent(id)}`;
}

/** GET /api/scans/history?repo=…: every scan of one image repository (story 014). */
export function scanHistoryUrl(repo: string): string {
  return `${SCANS_URL}/history?repo=${encodeURIComponent(repo)}`;
}

/** While any job is queued or running, poll this often. */
export const SCAN_POLL_MS = 2_000;

export type ScanStatus = 'queued' | 'running' | 'succeeded' | 'failed';
export type ScanTrigger = 'user' | 'schedule' | 'upgrade';

/** A succeeded scan's findings per severity. */
export interface SeverityCountsData {
  critical: number;
  high: number;
  medium: number;
  low: number;
  unknown: number;
}

/** One scan job, as the API returns it. */
export interface ScanJob {
  id: string;
  imageId: string; // "sha256:…"
  imageRef: string; // "nginx:1.25.3"; '' when the image was untagged
  status: ScanStatus;
  trigger: ScanTrigger;
  triggeredBy: string | null; // username; null = schedule, or the user was deleted
  scheduleName: string | null; // null until story 022
  queuedAt: string;
  startedAt: string | null;
  finishedAt: string | null;
  error: string; // '' unless failed
  counts: SeverityCountsData | null; // only when succeeded
}

/** A job POST /api/scans queued, or the image's existing job (created false). */
export type EnqueuedJob = ScanJob & { created: boolean };

export type EnqueueResult =
  | { kind: 'ok'; jobs: EnqueuedJob[]; missing: string[] }
  /** 503 runtime_unavailable; runtimeInterceptor has already marked the runtime down. */
  | { kind: 'runtime-down' }
  | { kind: 'failed'; reason: 'server' | 'unreachable' };

export type ListScansResult =
  | { kind: 'ok'; active: ScanJob[]; recent: ScanJob[] }
  | { kind: 'failed'; reason: 'server' | 'unreachable' };

/** GET /api/scans/latest: each image's newest job, and its newest succeeded job (story 013). */
export type LatestScansResult =
  | { kind: 'ok'; scans: ScanJob[]; succeeded: ScanJob[] }
  | { kind: 'failed'; reason: 'server' | 'unreachable' };

/** GET /api/scans/history: a repository's scans, newest first (story 014). */
export type ScanHistoryResult =
  | { kind: 'ok'; repository: string; scans: ScanJob[] }
  /** 400 invalid_repository: the repo parameter can't name a repository. */
  | { kind: 'invalid' }
  | { kind: 'failed'; reason: 'server' | 'unreachable' };

/** A vulnerability severity as Trivy reports it. */
export type Severity = 'CRITICAL' | 'HIGH' | 'MEDIUM' | 'LOW' | 'UNKNOWN';

/**
 * One row of a scan result: the scan's vulnerabilities grouped by (severity,
 * CVE ID, package, installed version), the key the severity counts use.
 */
export interface Finding {
  vulnerabilityId: string; // "CVE-2024-6387", "GHSA-…"
  severity: Severity;
  pkgName: string;
  installedVersion: string;
  fixedVersion: string; // '' = no fix
  title: string;
  primaryUrl: string; // '' when Trivy gave none
  targets: string[];
}

/** A scan job with the details its result page shows. */
export type ScanDetail = ScanJob & {
  trivyVersion: string; // '' until the scan has run
  dbUpdatedAt: string | null;
};

export type GetScanResult =
  | { kind: 'ok'; scan: ScanDetail; findings: Finding[] }
  | { kind: 'not-found' }
  | { kind: 'failed'; reason: 'server' | 'unreachable' };

export function isActive(job: ScanJob | undefined): boolean {
  return job?.status === 'queued' || job?.status === 'running';
}

const STATUSES: readonly string[] = ['queued', 'running', 'succeeded', 'failed'];
const TRIGGERS: readonly string[] = ['user', 'schedule', 'upgrade'];
const COUNT_KEYS = ['critical', 'high', 'medium', 'low', 'unknown'] as const;

const strOrNull = (v: unknown) => v === null || typeof v === 'string';

function isCounts(v: unknown): v is SeverityCountsData {
  if (typeof v !== 'object' || v === null) return false;
  const r = v as Record<string, unknown>;
  return COUNT_KEYS.every((k) => typeof r[k] === 'number');
}

export function isScanJob(v: unknown): v is ScanJob {
  if (typeof v !== 'object' || v === null) return false;
  const r = v as Record<string, unknown>;
  return (
    typeof r['id'] === 'string' &&
    typeof r['imageId'] === 'string' &&
    typeof r['imageRef'] === 'string' &&
    STATUSES.includes(r['status'] as string) &&
    TRIGGERS.includes(r['trigger'] as string) &&
    strOrNull(r['triggeredBy']) &&
    strOrNull(r['scheduleName']) &&
    typeof r['queuedAt'] === 'string' &&
    strOrNull(r['startedAt']) &&
    strOrNull(r['finishedAt']) &&
    typeof r['error'] === 'string' &&
    (r['counts'] === null || isCounts(r['counts']))
  );
}

export function isEnqueuedJob(v: unknown): v is EnqueuedJob {
  return isScanJob(v) && typeof (v as unknown as Record<string, unknown>)['created'] === 'boolean';
}

const SEVERITY_VALUES: readonly string[] = ['CRITICAL', 'HIGH', 'MEDIUM', 'LOW', 'UNKNOWN'];

export function isFinding(v: unknown): v is Finding {
  if (typeof v !== 'object' || v === null) return false;
  const r = v as Record<string, unknown>;
  return (
    typeof r['vulnerabilityId'] === 'string' &&
    SEVERITY_VALUES.includes(r['severity'] as string) &&
    typeof r['pkgName'] === 'string' &&
    typeof r['installedVersion'] === 'string' &&
    typeof r['fixedVersion'] === 'string' &&
    typeof r['title'] === 'string' &&
    typeof r['primaryUrl'] === 'string' &&
    Array.isArray(r['targets']) &&
    r['targets'].every((t) => typeof t === 'string')
  );
}

export function isScanDetail(v: unknown): v is ScanDetail {
  if (!isScanJob(v)) return false;
  const r = v as unknown as Record<string, unknown>;
  return typeof r['trivyVersion'] === 'string' && strOrNull(r['dbUpdatedAt']);
}
