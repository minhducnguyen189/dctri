import { CompareRow, SeverityCountsData, isCompareRow, isCounts } from '../scans/scans.model';

/** POST/GET /api/evaluations (internal/httpapi/evaluations.go, story 017). */
export const EVALUATIONS_URL = '/api/evaluations';

/** GET /api/evaluations/{id}: one evaluation, with the first rows of each group. */
export function evaluationUrl(id: string): string {
  return `${EVALUATIONS_URL}/${encodeURIComponent(id)}`;
}

/** GET /api/evaluations?imageId=…: the newest evaluation per candidate tag, counts only. */
export function evaluationsForImageUrl(imageId: string): string {
  return `${EVALUATIONS_URL}?imageId=${encodeURIComponent(imageId)}`;
}

export type EvaluationStatus = 'queued' | 'running' | 'succeeded' | 'failed';
export type EvaluationStep = 'current_scan' | 'pull' | 'candidate_scan';
export type EvaluationErrorCode =
  | 'not_found'
  | 'unauthorized'
  | 'rate_limited'
  | 'unreachable'
  | 'no_space'
  | 'failed'
  | 'scan_failed'
  | 'interrupted'
  | 'user_deleted'
  | 'timed_out';

/** Pull progress; total is 0 when the engine reported no sizes. */
export interface PullProgress {
  current: number;
  total: number;
  layers: number;
  layersDone: number;
}

/** One group of the comparison: counts per severity, its size, and its first rows. */
export interface EvaluationGroup {
  counts: SeverityCountsData;
  total: number;
  rows: CompareRow[]; // first 5 from GET /api/evaluations/{id}; [] in the list
}

export interface Evaluation {
  id: string;
  imageId: string;
  repository: string; // "nginx", "ghcr.io/owner/name"
  registry: string; // "Docker Hub"; the host for other registries
  currentTag: string;
  candidateTag: string;
  status: EvaluationStatus;
  step: EvaluationStep | null;
  currentScanId: string | null;
  currentScanReused: boolean;
  currentScanFinishedAt: string | null; // the reused scan's finish
  candidateScanId: string | null;
  failedScanId: string | null;
  pulledSize: number;
  downloaded: boolean;
  progress: PullProgress | null;
  blockedBy: string; // while queued: the candidate tag it waits for
  error: { code: EvaluationErrorCode; message: string } | null;
  triggeredBy: string | null;
  queuedAt: string;
  finishedAt: string | null;
  dbUpdatedAt: { current: string | null; candidate: string | null } | null;
  wouldFix: EvaluationGroup | null;
  wouldIntroduce: EvaluationGroup | null;
  stillPresent: EvaluationGroup | null;
}

export type StartEvaluationResult =
  | { kind: 'ok'; evaluation: Evaluation; created: boolean }
  /** 400 invalid_request */
  | { kind: 'invalid' }
  /** 404 image_not_found */
  | { kind: 'image-gone' }
  /** 503 runtime_unavailable; runtimeInterceptor has already marked the runtime down. */
  | { kind: 'runtime-down' }
  | { kind: 'failed'; reason: 'server' | 'unreachable' };

export type GetEvaluationResult =
  | { kind: 'ok'; evaluation: Evaluation }
  | { kind: 'not-found' }
  | { kind: 'failed'; reason: 'server' | 'unreachable' };

export type ListEvaluationsResult =
  { kind: 'ok'; evaluations: Evaluation[] } | { kind: 'failed'; reason: 'server' | 'unreachable' };

export function isEvaluationActive(e: Evaluation | null | undefined): boolean {
  return e?.status === 'queued' || e?.status === 'running';
}

const STATUSES: readonly string[] = ['queued', 'running', 'succeeded', 'failed'];
const STEPS: readonly string[] = ['current_scan', 'pull', 'candidate_scan'];
const CODES: readonly string[] = [
  'not_found',
  'unauthorized',
  'rate_limited',
  'unreachable',
  'no_space',
  'failed',
  'scan_failed',
  'interrupted',
  'user_deleted',
  'timed_out',
];

const str = (v: unknown) => typeof v === 'string';
const strOrNull = (v: unknown) => v === null || typeof v === 'string';
const num = (v: unknown) => typeof v === 'number' && Number.isFinite(v);
const rec = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null;

function isProgress(v: unknown): v is PullProgress {
  return rec(v) && num(v['current']) && num(v['total']) && num(v['layers']) && num(v['layersDone']);
}

function isGroup(v: unknown): v is EvaluationGroup {
  return (
    rec(v) &&
    isCounts(v['counts']) &&
    num(v['total']) &&
    Array.isArray(v['rows']) &&
    v['rows'].every(isCompareRow)
  );
}

const groupOrNull = (v: unknown) => v === null || isGroup(v);

export function isEvaluation(v: unknown): v is Evaluation {
  if (!rec(v)) return false;
  const err = v['error'];
  const db = v['dbUpdatedAt'];
  return (
    str(v['id']) &&
    str(v['imageId']) &&
    str(v['repository']) &&
    str(v['registry']) &&
    str(v['currentTag']) &&
    str(v['candidateTag']) &&
    STATUSES.includes(v['status'] as string) &&
    (v['step'] === null || STEPS.includes(v['step'] as string)) &&
    strOrNull(v['currentScanId']) &&
    typeof v['currentScanReused'] === 'boolean' &&
    strOrNull(v['currentScanFinishedAt']) &&
    strOrNull(v['candidateScanId']) &&
    strOrNull(v['failedScanId']) &&
    num(v['pulledSize']) &&
    typeof v['downloaded'] === 'boolean' &&
    (v['progress'] === null || isProgress(v['progress'])) &&
    str(v['blockedBy']) &&
    (err === null || (rec(err) && CODES.includes(err['code'] as string) && str(err['message']))) &&
    strOrNull(v['triggeredBy']) &&
    str(v['queuedAt']) &&
    strOrNull(v['finishedAt']) &&
    (db === null || (rec(db) && strOrNull(db['current']) && strOrNull(db['candidate']))) &&
    groupOrNull(v['wouldFix']) &&
    groupOrNull(v['wouldIntroduce']) &&
    groupOrNull(v['stillPresent'])
  );
}
