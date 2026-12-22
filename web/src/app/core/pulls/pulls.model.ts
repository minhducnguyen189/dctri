import { PullProgress } from '../evaluations/evaluations.model';

/** POST/GET /api/pulls (internal/httpapi/pulls.go, story 020). */
export const PULLS_URL = '/api/pulls';

/** GET /api/pulls/{id}: one pull. */
export function pullUrl(id: string): string {
  return `${PULLS_URL}/${encodeURIComponent(id)}`;
}

/** GET /api/pulls?repository=…: the newest pull per tag of one repository. */
export function pullsForRepositoryUrl(repository: string): string {
  return `${PULLS_URL}?repository=${encodeURIComponent(repository)}`;
}

export type PullStatus = 'running' | 'succeeded' | 'up_to_date' | 'failed';

/** engine.PullCode values, plus runtime_unavailable. */
export type PullErrorCode =
  | 'not_found'
  | 'unauthorized'
  | 'rate_limited'
  | 'unreachable'
  | 'no_space'
  | 'failed'
  | 'runtime_unavailable';

export interface PullJob {
  id: string;
  ref: string; // "nginx:1.27.3"
  repository: string;
  tag: string;
  registry: string; // "Docker Hub"; the host for other registries
  status: PullStatus;
  progress: PullProgress;
  scanAfter: boolean;
  imageId: string | null; // set once succeeded or up to date
  size: number; // bytes on disk of the pulled image
  scanId: string | null; // the scan queued after the pull
  scanError: string; // '' unless the scan couldn't be queued
  error: { code: PullErrorCode; message: string } | null;
  startedAt: string;
  finishedAt: string | null;
}

export type StartPullResult =
  | { kind: 'ok'; job: PullJob; created: boolean }
  /** 400 invalid_request */
  | { kind: 'invalid' }
  | { kind: 'failed'; reason: 'server' | 'unreachable' };

export type GetPullResult =
  | { kind: 'ok'; job: PullJob }
  /** 404: dctri restarted, or the job aged out. */
  | { kind: 'gone' }
  | { kind: 'failed'; reason: 'server' | 'unreachable' };

export type ListPullsResult =
  { kind: 'ok'; pulls: PullJob[] } | { kind: 'failed'; reason: 'server' | 'unreachable' };

export function isPullActive(j: PullJob | null | undefined): boolean {
  return j?.status === 'running';
}

const STATUSES: readonly string[] = ['running', 'succeeded', 'up_to_date', 'failed'];

const str = (v: unknown) => typeof v === 'string';
const strOrNull = (v: unknown) => v === null || typeof v === 'string';
const num = (v: unknown) => typeof v === 'number' && Number.isFinite(v);
const rec = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null;

function isProgress(v: unknown): v is PullProgress {
  return rec(v) && num(v['current']) && num(v['total']) && num(v['layers']) && num(v['layersDone']);
}

export function isPullJob(v: unknown): v is PullJob {
  if (!rec(v)) return false;
  const err = v['error'];
  return (
    str(v['id']) &&
    str(v['ref']) &&
    str(v['repository']) &&
    str(v['tag']) &&
    str(v['registry']) &&
    STATUSES.includes(v['status'] as string) &&
    isProgress(v['progress']) &&
    typeof v['scanAfter'] === 'boolean' &&
    strOrNull(v['imageId']) &&
    num(v['size']) &&
    strOrNull(v['scanId']) &&
    str(v['scanError']) &&
    (err === null || (rec(err) && str(err['code']) && str(err['message']))) &&
    str(v['startedAt']) &&
    strOrNull(v['finishedAt'])
  );
}
