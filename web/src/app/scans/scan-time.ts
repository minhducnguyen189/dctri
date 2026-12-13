import { ScanJob } from '../core/scans/scans.model';

const time = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit' });
const dayTime = new Intl.DateTimeFormat('en-US', {
  month: 'short',
  day: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
});

/** "10:14" for today, "Dec 11, 02:00" for any other day, in local time. */
export function queuedLabel(iso: string, now: Date): string {
  const d = new Date(iso);
  return d.toDateString() === now.toDateString() ? time.format(d) : dayTime.format(d);
}

/**
 * "—" while queued; elapsed time while running; finished − started once
 * done. m:ss, or h:mm:ss past an hour.
 */
export function durationLabel(
  job: Pick<ScanJob, 'status' | 'startedAt' | 'finishedAt'>,
  now: Date,
): string {
  if (!job.startedAt) return '—';
  const end = job.finishedAt ? new Date(job.finishedAt) : now;
  const total = Math.max(0, Math.floor((end.getTime() - new Date(job.startedAt).getTime()) / 1000));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = String(total % 60).padStart(2, '0');
  return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${s}` : `${m}:${s}`;
}

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

/**
 * How long ago iso was, for the Images page's "scanned …" (story 013):
 * "just now", "5 min ago", "2 h ago", "3 d ago", then the local date
 * "2026-11-02" from 30 days on. A time in the future (clock skew) is "just now".
 */
export function relativeTime(iso: string, now: Date): string {
  const d = new Date(iso);
  const ago = now.getTime() - d.getTime();
  if (ago < MINUTE) return 'just now';
  if (ago < HOUR) return `${Math.floor(ago / MINUTE)} min ago`;
  if (ago < DAY) return `${Math.floor(ago / HOUR)} h ago`;
  if (ago < 30 * DAY) return `${Math.floor(ago / DAY)} d ago`;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}
