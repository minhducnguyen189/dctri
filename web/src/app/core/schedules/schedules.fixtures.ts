import { Schedule } from './schedules.model';

/** A daily schedule for tests; override what the test cares about. */
export function schedule(over: Partial<Schedule> = {}): Schedule {
  return {
    id: '0190a000-0000-7000-8000-000000000021',
    name: 'nightly',
    frequency: 'daily',
    time: '02:00',
    weekday: null,
    cron: '',
    scope: 'all',
    repositories: [],
    enabled: true,
    nextRun: '2026-12-09T02:00:00+01:00',
    lastRun: { at: '2026-12-08T02:00:00+01:00', succeeded: 13, failed: 1, pending: 0, error: '' },
    ...over,
  };
}

/** A disabled weekly schedule for two repositories. */
export function weekly(over: Partial<Schedule> = {}): Schedule {
  return schedule({
    id: '0190a000-0000-7000-8000-000000000022',
    name: 'weekly-db',
    frequency: 'weekly',
    time: '03:30',
    weekday: 0,
    scope: 'selected',
    repositories: ['postgres', 'redis'],
    enabled: false,
    nextRun: null,
    lastRun: null,
    ...over,
  });
}
