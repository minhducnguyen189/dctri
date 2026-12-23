/** GET /api/upgrades (internal/httpapi/upgrades.go, story 021). */
export const UPGRADES_URL = '/api/upgrades';

/** GET /api/upgrades/{id}: one upgrade with its log lines. */
export function upgradeUrl(id: string): string {
  return `${UPGRADES_URL}/${encodeURIComponent(id)}`;
}

/** GET: the images a container can be upgraded to. */
export function upgradeOptionsUrl(containerId: string): string {
  return `/api/containers/${encodeURIComponent(containerId)}/upgrade-options`;
}

/** POST {ref, imageId}: start an upgrade. */
export function startUpgradeUrl(containerId: string): string {
  return `/api/containers/${encodeURIComponent(containerId)}/upgrade`;
}

export type UpgradeStatus = 'running' | 'succeeded' | 'rolled_back' | 'rollback_failed';
export type UpgradeStep =
  'stopping' | 'creating' | 'starting' | 'waiting' | 'finishing' | 'rolling_back';

/** Why a container can't be upgraded (engine.Blocked* codes). */
export type BlockedCode =
  | 'auto_remove'
  | 'swarm'
  | 'systemd'
  | 'pod_network'
  | 'shared_network'
  | 'old_exists'
  | 'image_missing';

export interface SevereCounts {
  critical: number;
  high: number;
}

/** A local image the container can be recreated on. */
export interface UpgradeOption {
  ref: string; // sent back to start the upgrade
  label: string; // "nginx:1.27.3"
  imageId: string;
  created: string | null;
  older: boolean; // built before the current image
  sameTag: boolean; // the tag the container already uses, pulled again
  readyWithinSeconds: number;
  fixes: SevereCounts | null; // null unless both images are scanned
  adds: SevereCounts | null;
}

export interface UpgradeBlock {
  code: BlockedCode | string;
  detail: string;
}

/** A container and what it can be upgraded to. */
export interface UpgradeSource {
  containerName: string;
  currentRef: string;
  currentLabel: string;
  repository: string; // '' when unknown
  imageId: string;
  imageExists: boolean;
  composeProject: string;
  inPod: boolean;
  podName: string; // '' when unknown
  blocked: UpgradeBlock | null;
  options: UpgradeOption[]; // newest build first
}

export interface Upgrade {
  id: string;
  containerName: string;
  oldContainerId: string;
  newContainerId: string; // '' until created
  oldImage: string;
  newImage: string;
  status: UpgradeStatus;
  step: UpgradeStep;
  hasHealth: boolean;
  oldKept: boolean; // succeeded, but the old container couldn't be removed
  error: string; // why it failed, or why the old container was kept
  rollbackError: string;
  hasLog: boolean;
  newContainerLeft: boolean; // rollback failed with the new container still there
  scanId: string | null;
  scanError: string;
  triggeredBy: string | null; // null once the user is deleted
  startedAt: string;
  finishedAt: string | null;
}

export interface UpgradeDetail extends Upgrade {
  logTail: string;
}

/** Why the options couldn't be loaded, or an upgrade wasn't started. */
export type UpgradeProblem =
  /** 409 image_changed: the tag moved or was removed since the list loaded. */
  | { kind: 'image-changed' }
  | { kind: 'not-running' }
  | { kind: 'busy' }
  /** 409 self_container: dctri's own container. */
  | { kind: 'self' }
  /** 422 runtime_error: the engine's own text. */
  | { kind: 'runtime-error'; message: string }
  | { kind: 'server' }
  | { kind: 'unreachable' };

type Refused =
  /** 404 container_not_found */
  | { kind: 'gone' }
  /** 503 runtime_unavailable; runtimeInterceptor has already marked the runtime down. */
  | { kind: 'runtime-down' }
  | { kind: 'problem'; problem: UpgradeProblem };

export type UpgradeOptionsResult = { kind: 'ok'; source: UpgradeSource } | Refused;

export type StartUpgradeResult =
  | { kind: 'ok'; upgrade: Upgrade }
  /** 409 upgrade_blocked */
  | { kind: 'blocked'; block: UpgradeBlock }
  | Refused;

export type ListUpgradesResult = { kind: 'ok'; upgrades: Upgrade[] } | { kind: 'failed' };
export type GetUpgradeResult = { kind: 'ok'; upgrade: UpgradeDetail } | { kind: 'failed' };

export function isUpgradeActive(u: Upgrade): boolean {
  return u.status === 'running';
}

const STATUSES: readonly unknown[] = ['running', 'succeeded', 'rolled_back', 'rollback_failed'];
const STEPS: readonly unknown[] = [
  'stopping',
  'creating',
  'starting',
  'waiting',
  'finishing',
  'rolling_back',
];

type Rec = Record<string, unknown>;
const rec = (v: unknown): v is Rec => typeof v === 'object' && v !== null;
const str = (v: unknown) => typeof v === 'string';
const strOrNull = (v: unknown) => v === null || typeof v === 'string';
const all = (r: Rec, check: (v: unknown) => boolean, ...keys: string[]) =>
  keys.every((k) => check(r[k]));
const bool = (v: unknown) => typeof v === 'boolean';
const num = (v: unknown) => typeof v === 'number' && Number.isFinite(v);
const counts = (v: unknown) => v === null || (rec(v) && all(v, num, 'critical', 'high'));

export function isUpgradeBlock(v: unknown): v is UpgradeBlock {
  return rec(v) && all(v, str, 'code', 'detail');
}

function isUpgradeOption(v: unknown): v is UpgradeOption {
  return (
    rec(v) &&
    all(v, str, 'ref', 'label', 'imageId') &&
    strOrNull(v['created']) &&
    all(v, bool, 'older', 'sameTag') &&
    num(v['readyWithinSeconds']) &&
    all(v, counts, 'fixes', 'adds')
  );
}

export function isUpgradeSource(v: unknown): v is UpgradeSource {
  return (
    rec(v) &&
    all(
      v,
      str,
      'containerName',
      'currentRef',
      'currentLabel',
      'repository',
      'imageId',
      'composeProject',
      'podName',
    ) &&
    all(v, bool, 'imageExists', 'inPod') &&
    (v['blocked'] === null || isUpgradeBlock(v['blocked'])) &&
    Array.isArray(v['options']) &&
    v['options'].every(isUpgradeOption)
  );
}

export function isUpgrade(v: unknown): v is Upgrade {
  return (
    rec(v) &&
    all(
      v,
      str,
      'id',
      'containerName',
      'oldContainerId',
      'newContainerId',
      'oldImage',
      'newImage',
      'error',
      'rollbackError',
      'scanError',
      'startedAt',
    ) &&
    STATUSES.includes(v['status']) &&
    STEPS.includes(v['step']) &&
    all(v, bool, 'hasHealth', 'oldKept', 'hasLog', 'newContainerLeft') &&
    all(v, strOrNull, 'scanId', 'triggeredBy', 'finishedAt')
  );
}

export function isUpgradeDetail(v: unknown): v is UpgradeDetail {
  return isUpgrade(v) && str((v as unknown as Rec)['logTail']);
}
