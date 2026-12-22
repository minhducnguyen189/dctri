import { pullJob, pulled } from '../core/pulls/pulls.fixtures';
import {
  canRetryPull,
  errorLead,
  progressLine,
  pullAnnouncement,
  pullChip,
  pullPercent,
  pulledHeadline,
  scanLine,
} from './pull-messages';

describe('pull messages', () => {
  it('progressLine shows layers and bytes, layers only without sizes', () => {
    expect(progressLine(pullJob())).toBe('Downloading 4 / 7 layers · 112 / 187 MB');
    expect(
      progressLine(pullJob({ progress: { current: 0, total: 0, layers: 7, layersDone: 2 } })),
    ).toBe('Downloading 2 / 7 layers');
    expect(
      progressLine(
        pullJob({ progress: { current: 950_000, total: 1_200_000, layers: 2, layersDone: 1 } }),
      ),
    ).toBe('Downloading 1 / 2 layers · 950 kB / 1.2 MB');
    expect(
      progressLine(pullJob({ progress: { current: 0, total: 0, layers: 0, layersDone: 0 } })),
    ).toBe('Starting the pull…');
  });

  it('pullPercent is null without sizes or once finished', () => {
    expect(pullPercent(pullJob())).toBe(60);
    expect(
      pullPercent(pullJob({ progress: { current: 0, total: 0, layers: 3, layersDone: 0 } })),
    ).toBeNull();
    expect(pullPercent(pulled())).toBeNull();
  });

  it('errorLead names every code, with the registry for a rate limit', () => {
    expect(errorLead('not_found', 'Docker Hub')).toBe('This tag doesn’t exist on the registry.');
    expect(errorLead('unauthorized', 'Docker Hub')).toContain('refused access');
    expect(errorLead('rate_limited', 'Docker Hub')).toBe(
      'Docker Hub is rate-limiting pulls. Try again later.',
    );
    expect(errorLead('rate_limited', '')).toBe(
      'The registry is rate-limiting pulls. Try again later.',
    );
    expect(errorLead('unreachable', 'x')).toBe('dctri couldn’t reach the registry.');
    expect(errorLead('no_space', 'x')).toBe('The host is out of disk space.');
    expect(errorLead('runtime_unavailable', 'x')).toBe('The container runtime isn’t responding.');
    expect(errorLead('failed', 'x')).toBe('The pull failed.');
  });

  it('canRetryPull only for codes a retry can fix', () => {
    for (const c of ['rate_limited', 'unreachable', 'failed', 'runtime_unavailable'])
      expect(canRetryPull(c)).toBe(true);
    for (const c of ['not_found', 'unauthorized', 'no_space']) expect(canRetryPull(c)).toBe(false);
  });

  it('describes a finished pull and its scan', () => {
    expect(pulledHeadline(pulled())).toBe('Pulled nginx:1.27.3 · 187 MB.');
    expect(scanLine(pulled())).toBe('A scan is queued.');
    expect(scanLine(pulled({ scanId: null }))).toBe('No scan was queued.');
    expect(scanLine(pulled({ scanId: null, scanError: 'x' }))).toContain('couldn’t be queued');
  });

  it('announces one line per state', () => {
    expect(pullAnnouncement(pullJob())).toBe('Pulling nginx:1.27.3');
    expect(pullAnnouncement(pulled())).toBe('Pulled nginx:1.27.3');
    expect(pullAnnouncement(pulled({ status: 'up_to_date' }))).toBe(
      'nginx:1.27.3 is already up to date',
    );
    expect(pullAnnouncement(pullJob({ status: 'failed' }))).toBe('Pull of nginx:1.27.3 failed');
  });

  it('pullChip maps status to tone and label', () => {
    expect(pullChip(pullJob())).toEqual({ tone: 'run', label: 'Pulling 60%' });
    expect(
      pullChip(pullJob({ progress: { current: 0, total: 0, layers: 1, layersDone: 0 } })),
    ).toEqual({ tone: 'run', label: 'Pulling' });
    expect(pullChip(pulled())).toEqual({ tone: 'ok', label: 'Pulled' });
    expect(pullChip(pulled({ status: 'up_to_date' }))).toEqual({ tone: 'ok', label: 'Pulled' });
    expect(pullChip(pullJob({ status: 'failed' }))).toEqual({ tone: 'bad', label: 'Pull failed' });
  });
});
