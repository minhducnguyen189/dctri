import { durationLabel, queuedLabel, relativeTime } from './scan-time';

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

  it('relativeTime steps from just now through minutes, hours and days to a date', () => {
    const ago = (ms: number) => new Date(now.getTime() - ms).toISOString();
    const s = 1000,
      m = 60 * s,
      h = 60 * m,
      d = 24 * h;
    expect(relativeTime(ago(59 * s), now)).toBe('just now');
    expect(relativeTime(ago(m), now)).toBe('1 min ago');
    expect(relativeTime(ago(59 * m + 59 * s), now)).toBe('59 min ago');
    expect(relativeTime(ago(h), now)).toBe('1 h ago');
    expect(relativeTime(ago(23 * h + 59 * m), now)).toBe('23 h ago');
    expect(relativeTime(ago(d), now)).toBe('1 d ago');
    expect(relativeTime(ago(29 * d + 23 * h), now)).toBe('29 d ago');
    expect(relativeTime(new Date(2026, 10, 12, 9, 0).toISOString(), now)).toBe('2026-11-12');
    expect(relativeTime(ago(-5 * m), now)).toBe('just now');
  });
});
