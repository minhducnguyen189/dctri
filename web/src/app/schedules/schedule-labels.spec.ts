import { schedule, weekly } from '../core/schedules/schedules.fixtures';
import { LastRun } from '../core/schedules/schedules.model';
import { lastRunLabel, scopeLabel, serverTime, whenLabel } from './schedule-labels';

describe('schedule labels', () => {
  it('whenLabel: daily, weekly and cron', () => {
    expect(whenLabel(schedule())).toBe('Daily at 02:00');
    expect(whenLabel(weekly())).toBe('Weekly on Sunday at 03:30');
    expect(whenLabel(weekly({ weekday: 6 }))).toBe('Weekly on Saturday at 03:30');
    expect(whenLabel(schedule({ frequency: 'cron', time: '', cron: '0 */6 * * *' }))).toBe(
      '0 */6 * * *',
    );
  });

  it('scopeLabel: all, up to two repositories, and more', () => {
    const repos = (...repositories: string[]) => scopeLabel(weekly({ repositories }));
    expect(scopeLabel(schedule())).toBe('All tagged images');
    expect(repos('nginx')).toBe('nginx');
    expect(repos('nginx', 'postgres')).toBe('nginx, postgres');
    expect(repos('nginx', 'postgres', 'redis')).toBe('nginx, postgres and 1 more');
  });

  it('lastRunLabel: every outcome, and an error before pending scans', () => {
    const label = (over: Partial<LastRun>) =>
      lastRunLabel({ at: '', succeeded: 0, failed: 0, pending: 0, error: '', ...over });
    expect(label({ error: 'runtime_unavailable' })).toBe('Failed: container runtime unreachable');
    expect(label({ error: 'list_images' })).toBe('Failed: couldn’t list images');
    expect(label({ error: 'internal', succeeded: 1, pending: 3 })).toBe('Failed: server error');
    expect(label({ error: 'new_code' as LastRun['error'] })).toBe('Failed: server error');
    expect(label({ succeeded: 4, failed: 1, pending: 9 })).toBe('Running: 5 of 14 done');
    expect(label({})).toBe('No images to scan');
    expect(label({ succeeded: 13, failed: 1 })).toBe('13 ok / 1 failed');
  });

  it('serverTime keeps the server’s clock, whatever the offset', () => {
    expect(serverTime('2026-12-09T02:00:00+01:00')).toBe('2026-12-09 02:00');
    expect(serverTime('2026-12-09T02:00:00-11:00')).toBe('2026-12-09 02:00');
    expect(serverTime('2026-12-09T02:00:00Z')).toBe('2026-12-09 02:00');
  });
});
