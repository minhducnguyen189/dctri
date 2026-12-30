import { UpdateInfo, UpdateRun } from './update.model';

export function updateRun(over: Partial<UpdateRun> = {}): UpdateRun {
  return {
    id: '0198a000-0000-7000-8000-000000000001',
    to: '1.2.0',
    status: 'running',
    step: 'pulling',
    progress: { current: 0, total: 0 },
    error: '',
    rollbackError: '',
    logTail: '',
    ...over,
  };
}

export function updateInfo(over: Partial<UpdateInfo> = {}): UpdateInfo {
  return {
    current: '1.1.0',
    currentReleaseUrl: 'https://github.com/minhducnguyen189/dctri/releases/tag/v1.1.0',
    checkedAt: '2026-12-30T09:00:00Z',
    latest: '1.2.0',
    releaseUrl: 'https://github.com/minhducnguyen189/dctri/releases/tag/v1.2.0',
    canUpdate: true,
    reason: '',
    update: null,
    ...over,
  };
}
