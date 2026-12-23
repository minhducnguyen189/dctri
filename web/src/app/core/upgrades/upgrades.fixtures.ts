import { Upgrade, UpgradeDetail, UpgradeOption, UpgradeSource } from './upgrades.model';

export const UPGRADE_ID = '01900000-0000-7000-8000-000000000081';
export const UPGRADE_SCAN = '01900000-0000-7000-8000-0000000000d9';
export const OLD_CTR = 'a'.repeat(64);
export const NEW_CTR = 'b'.repeat(64);
export const NGINX_LOG =
  'nginx: [emerg] unknown directive "http2_push_preload" in /etc/nginx/conf.d/site.conf:14\n' +
  'nginx: configuration file /etc/nginx/nginx.conf test failed';

export function upgradeOption(over: Partial<UpgradeOption> = {}): UpgradeOption {
  return {
    ref: 'docker.io/library/nginx:1.27.3',
    label: 'nginx:1.27.3',
    imageId: 'sha256:' + '1'.repeat(64),
    created: '2026-12-02T10:00:00Z',
    older: false,
    sameTag: false,
    readyWithinSeconds: 60,
    fixes: { critical: 3, high: 16 },
    adds: { critical: 0, high: 0 },
    ...over,
  };
}

/** web on nginx:1.25.3 in the compose project blog, with three other builds. */
export function upgradeSource(over: Partial<UpgradeSource> = {}): UpgradeSource {
  return {
    containerName: 'web',
    currentRef: 'nginx:1.25.3',
    currentLabel: 'nginx:1.25.3',
    repository: 'nginx',
    imageId: 'sha256:' + 'c'.repeat(64),
    imageExists: true,
    composeProject: 'blog',
    inPod: false,
    podName: '',
    blocked: null,
    options: [
      upgradeOption(),
      upgradeOption({
        ref: 'docker.io/library/nginx:1.26.2',
        label: 'nginx:1.26.2',
        imageId: 'sha256:' + '2'.repeat(64),
        created: '2026-08-14T10:00:00Z',
        fixes: { critical: 2, high: 11 },
        adds: { critical: 0, high: 1 },
      }),
      upgradeOption({
        ref: 'docker.io/library/nginx:1.24.0',
        label: 'nginx:1.24.0',
        imageId: 'sha256:' + '3'.repeat(64),
        created: '2023-04-11T10:00:00Z',
        older: true,
        fixes: null,
        adds: null,
      }),
    ],
    ...over,
  };
}

/** web being upgraded, waiting for its healthcheck; override for other states. */
export function upgrade(over: Partial<Upgrade> = {}): Upgrade {
  return {
    id: UPGRADE_ID,
    containerName: 'web',
    oldContainerId: OLD_CTR,
    newContainerId: NEW_CTR,
    oldImage: 'nginx:1.25.3',
    newImage: 'nginx:1.27.3',
    status: 'running',
    step: 'waiting',
    hasHealth: true,
    oldKept: false,
    error: '',
    rollbackError: '',
    hasLog: false,
    newContainerLeft: false,
    scanId: null,
    scanError: '',
    triggeredBy: 'alice',
    startedAt: '2026-12-23T14:02:00Z',
    finishedAt: null,
    ...over,
  };
}

export function upgraded(over: Partial<Upgrade> = {}): Upgrade {
  return upgrade({
    status: 'succeeded',
    step: 'finishing',
    scanId: UPGRADE_SCAN,
    finishedAt: '2026-12-23T14:02:20Z',
    ...over,
  });
}

export function rolledBack(over: Partial<Upgrade> = {}): Upgrade {
  return upgrade({
    status: 'rolled_back',
    step: 'rolling_back',
    error: 'The new container exited with code 1.',
    hasLog: true,
    finishedAt: '2026-12-23T14:02:20Z',
    ...over,
  });
}

export function rollbackFailed(over: Partial<Upgrade> = {}): Upgrade {
  return rolledBack({
    status: 'rollback_failed',
    rollbackError: 'driver failed programming external connectivity: port is already allocated',
    ...over,
  });
}

export function withLog(u: Upgrade, logTail = NGINX_LOG): UpgradeDetail {
  return { ...u, logTail };
}
