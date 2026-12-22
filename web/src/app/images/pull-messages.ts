import { PullErrorCode, PullJob } from '../core/pulls/pulls.model';
import { ChipTone } from '../shared/status-chip/status-chip';
import { formatSize } from './image-rows';

/** "112 / 187 MB", or "950 kB / 1.2 MB" when the units differ. */
function bytesPair(current: number, total: number): string {
  const a = formatSize(current);
  const b = formatSize(total);
  const [an, au] = a.split(' ');
  const [, bu] = b.split(' ');
  return au === bu ? `${an} / ${b}` : `${a} / ${b}`;
}

/**
 * The bold line while a pull runs: "Downloading 4 / 7 layers · 112 / 187 MB",
 * layers only until (or unless) the engine reports sizes.
 */
export function progressLine(j: PullJob): string {
  const p = j.progress;
  if (p.layers === 0) return 'Starting the pull…';
  const layers = `Downloading ${p.layersDone} / ${p.layers} layers`;
  return p.total > 0 ? `${layers} · ${bytesPair(p.current, p.total)}` : layers;
}

/** Percent for the bar, or null for an indeterminate one. */
export function pullPercent(j: PullJob): number | null {
  const p = j.progress;
  if (j.status !== 'running' || p.total <= 0) return null;
  return Math.min(100, Math.round((p.current / p.total) * 100));
}

/** The plain lead line above the engine's own message (AC 3). */
export function errorLead(code: PullErrorCode | string, registry: string): string {
  switch (code) {
    case 'not_found':
      return 'This tag doesn’t exist on the registry.';
    case 'unauthorized':
      return 'The registry refused access. dctri only pulls public images.';
    case 'rate_limited':
      return `${registry || 'The registry'} is rate-limiting pulls. Try again later.`;
    case 'unreachable':
      return 'dctri couldn’t reach the registry.';
    case 'no_space':
      return 'The host is out of disk space.';
    case 'runtime_unavailable':
      return 'The container runtime isn’t responding.';
    default:
      return 'The pull failed.';
  }
}

/** Codes worth a Try again: the same pull may work a little later. */
export function canRetryPull(code: PullErrorCode | string): boolean {
  return (
    code === 'rate_limited' ||
    code === 'unreachable' ||
    code === 'failed' ||
    code === 'runtime_unavailable'
  );
}

/** "Pulled nginx:1.27.3 · 187 MB." */
export function pulledHeadline(j: PullJob): string {
  return `Pulled ${j.ref} · ${formatSize(j.size)}.`;
}

/** What happened to "Scan after pull" once the pull succeeded. */
export function scanLine(j: PullJob): string {
  if (j.scanId) return 'A scan is queued.';
  if (j.scanError) return 'The scan couldn’t be queued — scan it from the image page.';
  return 'No scan was queued.';
}

/** One announcement per state, never per byte. */
export function pullAnnouncement(j: PullJob): string {
  switch (j.status) {
    case 'running':
      return `Pulling ${j.ref}`;
    case 'succeeded':
      return `Pulled ${j.ref}`;
    case 'up_to_date':
      return `${j.ref} is already up to date`;
    case 'failed':
      return `Pull of ${j.ref} failed`;
  }
}

/** A tag row's pull chip (StatusChip tone and label). */
export function pullChip(j: PullJob): { tone: ChipTone; label: string } {
  switch (j.status) {
    case 'running': {
      const pct = pullPercent(j);
      return { tone: 'run', label: pct === null ? 'Pulling' : `Pulling ${pct}%` };
    }
    case 'failed':
      return { tone: 'bad', label: 'Pull failed' };
    default:
      return { tone: 'ok', label: 'Pulled' };
  }
}
