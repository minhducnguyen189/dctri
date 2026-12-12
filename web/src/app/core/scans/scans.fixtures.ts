import { ScanJob } from './scans.model';

/** A 64-hex image id made of the digit d. */
export function hexId(d: string): string {
  return `sha256:${d.repeat(64)}`;
}

/** A scan job for tests; override what the test cares about. */
export function job(over: Partial<ScanJob> = {}): ScanJob {
  return {
    id: '0190a000-0000-7000-8000-000000000001',
    imageId: hexId('a'),
    imageRef: 'nginx:1.25.3',
    status: 'queued',
    trigger: 'user',
    triggeredBy: 'alice',
    scheduleName: null,
    queuedAt: '2026-12-12T10:14:00.000Z',
    startedAt: null,
    finishedAt: null,
    error: '',
    counts: null,
    ...over,
  };
}
