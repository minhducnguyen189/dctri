import { PullJob } from './pulls.model';

export const PULL_ID = '01900000-0000-7000-8000-000000000071';
export const PULLED_IMAGE = 'sha256:' + 'b'.repeat(64);
export const PULL_SCAN = '01900000-0000-7000-8000-0000000000c9';

/** A running pull of nginx:1.27.3, sizes known; override for other states. */
export function pullJob(over: Partial<PullJob> = {}): PullJob {
  return {
    id: PULL_ID,
    ref: 'nginx:1.27.3',
    repository: 'nginx',
    tag: '1.27.3',
    registry: 'Docker Hub',
    status: 'running',
    progress: { current: 112_000_000, total: 187_000_000, layers: 7, layersDone: 4 },
    scanAfter: true,
    imageId: null,
    size: 0,
    scanId: null,
    scanError: '',
    error: null,
    startedAt: '2026-12-22T10:00:00.000Z',
    finishedAt: null,
    ...over,
  };
}

/** The same pull, finished. */
export function pulled(over: Partial<PullJob> = {}): PullJob {
  return pullJob({
    status: 'succeeded',
    progress: { current: 187_000_000, total: 187_000_000, layers: 7, layersDone: 7 },
    imageId: PULLED_IMAGE,
    size: 187_000_000,
    scanId: PULL_SCAN,
    finishedAt: '2026-12-22T10:01:00.000Z',
    ...over,
  });
}
