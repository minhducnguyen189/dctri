import { durationLabel, queuedLabel } from './scan-time';

describe('scan time labels', () => {
  const now = new Date(2026, 11, 12, 10, 15, 0);

  it('queuedLabel shows the time today and the date otherwise', () => {
    expect(queuedLabel(new Date(2026, 11, 12, 10, 14).toISOString(), now)).toBe('10:14');
    expect(queuedLabel(new Date(2026, 11, 11, 2, 0).toISOString(), now)).toBe('Dec 11, 02:00');
  });

  it('durationLabel covers queued, running, finished and long scans', () => {
    const at = (min: number, sec = 0) => new Date(2026, 11, 12, 10, min, sec).toISOString();
    expect(durationLabel({ status: 'queued', startedAt: null, finishedAt: null }, now)).toBe('—');
    expect(durationLabel({ status: 'running', startedAt: at(14, 18), finishedAt: null }, now)).toBe(
      '0:42',
    );
    expect(
      durationLabel({ status: 'succeeded', startedAt: at(0), finishedAt: at(3, 5) }, now),
    ).toBe('3:05');
    const start = new Date(2026, 11, 12, 8, 0, 0).toISOString();
    expect(durationLabel({ status: 'failed', startedAt: start, finishedAt: at(5, 9) }, now)).toBe(
      '2:05:09',
    );
  });
});
