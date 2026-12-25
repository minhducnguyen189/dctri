import { LastRun, ScheduleInput } from '../core/schedules/schedules.model';

/** Indexed by ScheduleInput.weekday. */
export const WEEKDAYS = [
  'Sunday',
  'Monday',
  'Tuesday',
  'Wednesday',
  'Thursday',
  'Friday',
  'Saturday',
] as const;

/** "Daily at 02:00", "Weekly on Sunday at 03:30", or the cron expression. */
export function whenLabel(s: ScheduleInput): string {
  switch (s.frequency) {
    case 'daily':
      return `Daily at ${s.time}`;
    case 'weekly':
      return `Weekly on ${WEEKDAYS[s.weekday ?? 0]} at ${s.time}`;
    case 'cron':
      return s.cron;
  }
}

/** "All tagged images", "nginx, postgres", "nginx, postgres and 3 more". */
export function scopeLabel(s: ScheduleInput): string {
  if (s.scope === 'all') return 'All tagged images';
  const more = s.repositories.length - 2;
  return s.repositories.slice(0, 2).join(', ') + (more > 0 ? ` and ${more} more` : '');
}

/** The line under a run's time: "Running: 5 of 14 done", "13 ok / 1 failed", "Failed: …". */
export function lastRunLabel(run: LastRun): string {
  const { succeeded, failed, pending } = run;
  switch (run.error) {
    case '':
      break;
    case 'runtime_unavailable':
      return 'Failed: container runtime unreachable';
    case 'list_images':
      return 'Failed: couldn’t list images';
    default:
      return 'Failed: server error';
  }
  const done = succeeded + failed;
  if (pending > 0) return `Running: ${done} of ${done + pending} done`;
  return done === 0 ? 'No images to scan' : `${succeeded} ok / ${failed} failed`;
}

/**
 * "2026-12-09 02:00" from the server's "2026-12-09T02:00:00+01:00". Cut from the
 * text: DatePipe would convert it to the browser's timezone.
 */
export function serverTime(rfc3339: string): string {
  return rfc3339.slice(0, 16).replace('T', ' ');
}
