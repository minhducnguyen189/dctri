/** POST/GET /api/scans and GET /api/scans/latest (internal/httpapi/scans.go). */
export const SCANS_URL = '/api/scans';
export const SCANS_LATEST_URL = '/api/scans/latest';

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

export type LatestScansResult =
  { kind: 'ok'; scans: ScanJob[] } | { kind: 'failed'; reason: 'server' | 'unreachable' };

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
