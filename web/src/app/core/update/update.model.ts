/** GET and POST /api/update (internal/httpapi/selfupdate.go). */
export const UPDATE_URL = '/api/update';
/** POST, admin only: look for a new release now. */
export const UPDATE_CHECK_URL = '/api/update/check';

/** dctri itself checks once a day, unless asked; an open page asks it this often. */
export const UPDATE_REFRESH_MS = 60 * 60 * 1000;
/** And once this soon: right after its start, dctri is still checking. */
export const UPDATE_RECHECK_MS = 60 * 1000;
/** While an update runs, ask this often. */
export const UPDATE_POLL_MS = 2_000;
/** Without an answer for this long, dctri isn't coming back by itself. */
export const UPDATE_LOST_MS = 10 * 60 * 1000;

export const UPDATE_DOCS_URL = 'https://github.com/minhducnguyen189/dctri#updating-dctri';

export type UpdateStatus = 'running' | 'succeeded' | 'failed' | 'rolled_back' | 'rollback_failed';

/** The running or last update. error, rollbackError and logTail are only sent to the admin. */
export interface UpdateRun {
  id: string;
  to: string;
  status: UpdateStatus;
  step: string;
  progress: { current: number; total: number };
  error: string;
  rollbackError: string;
  logTail: string;
}

export interface UpdateInfo {
  current: string;
  /** '' when this build isn't a release; then there is nothing to check. */
  currentReleaseUrl: string;
  /** The last successful check; null before the first. */
  checkedAt: string | null;
  latest: string | null;
  releaseUrl: string;
  canUpdate: boolean;
  reason: string;
  update: UpdateRun | null;
}

/** Why an update didn't start. */
export type UpdateProblem =
  | { kind: 'busy'; what: 'scan' | 'evaluation' | 'pull' | 'upgrade' }
  | { kind: 'cannot'; reason: string }
  | { kind: 'no-update' }
  | { kind: 'unreachable' }
  | { kind: 'server' };

/** Why a check failed. registry: dctri got no usable answer from ghcr.io. */
export type CheckProblem = 'registry' | 'unreachable' | 'server';

export function isUpdateInfo(v: unknown): v is UpdateInfo {
  const i = v as Partial<UpdateInfo> | null;
  return (
    typeof i?.current === 'string' &&
    (i.latest === null || typeof i.latest === 'string') &&
    typeof i.canUpdate === 'boolean' &&
    (i.update === null || typeof i.update?.status === 'string')
  );
}

/** The last update ended, but not on the new version. */
export function hasFailed(run: UpdateRun | null | undefined): boolean {
  return !!run && run.status !== 'running' && run.status !== 'succeeded';
}

const REASONS: Record<string, string> = {
  pinned: 'This dctri runs a fixed version, so it can’t replace itself.',
  custom_image: 'This dctri runs an image from another registry or a local build.',
  not_in_container: 'dctri couldn’t find the container it runs in.',
  container_id_set: 'DCTRI_CONTAINER_ID is set, and the new container would keep the old ID.',
  runtime_unavailable: 'The container runtime isn’t reachable.',
  auto_remove: 'The dctri container was started with --rm.',
  swarm: 'Docker Swarm manages the dctri container.',
  systemd: 'systemd manages the dctri container.',
  old_exists: 'A container from an earlier update is still there. Its name ends in -dctri-old.',
};

/** Why there is no Update now, as a sentence. */
export function reasonText(reason: string): string {
  return REASONS[reason] ?? 'The dctri container has settings that can’t be carried over.';
}
