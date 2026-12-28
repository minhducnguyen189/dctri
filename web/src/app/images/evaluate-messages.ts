import { Evaluation, EvaluationStep } from '../core/evaluations/evaluations.model';
import { relativeTime } from '../scans/scan-time';
import { formatSize } from './image-rows';

/** The three steps, in order, with the stepper's labels. */
export const EVALUATION_STEPS: readonly { step: EvaluationStep; label: string }[] = [
  { step: 'current_scan', label: 'Scan current image' },
  { step: 'pull', label: 'Pull candidate' },
  { step: 'candidate_scan', label: 'Scan candidate' },
];

export type StepState = 'pending' | 'now' | 'done' | 'fail';

export interface StepView {
  label: string;
  state: StepState;
  note: string; // after the label, "· reused scan from 3 h ago"; '' = none
}

export const currentRef = (e: Evaluation) => `${e.repository}:${e.currentTag}`;
export const candidateRef = (e: Evaluation) => `${e.repository}:${e.candidateTag}`;

function stepIndex(e: Evaluation): number {
  if (e.status === 'succeeded') return EVALUATION_STEPS.length;
  if (e.status === 'queued' || e.step === null) return -1;
  return EVALUATION_STEPS.findIndex((s) => s.step === e.step);
}

/** The stepper: which steps are done, running or failed, with their notes. */
export function stepViews(e: Evaluation, now: Date): StepView[] {
  const at = stepIndex(e);
  return EVALUATION_STEPS.map(({ label }, i): StepView => {
    let state: StepState = 'pending';
    if (i < at) state = 'done';
    else if (i === at) state = e.status === 'failed' ? 'fail' : 'now';
    let note = '';
    if (i === 0 && state === 'done') {
      note =
        e.currentScanReused && e.currentScanFinishedAt
          ? `reused scan from ${relativeTime(e.currentScanFinishedAt, now)}`
          : 'scanned just now';
    } else if (i === 0 && state === 'now') {
      note = 'no scan from the last 24 hours';
    } else if (i === 1 && state === 'done' && e.pulledSize > 0) {
      note = formatSize(e.pulledSize);
    }
    return { label, state, note };
  });
}

/** The bold line under the heading while queued or running. */
export function stepLine(e: Evaluation): string {
  if (e.status === 'queued') {
    return e.blockedBy
      ? `Waiting for the evaluation of ${e.blockedBy} to finish`
      : 'Waiting to start';
  }
  switch (e.step) {
    case 'current_scan':
      return `Step 1 of 3 · Scanning the current image, ${currentRef(e)}`;
    case 'pull': {
      const p = e.progress;
      const base = `Step 2 of 3 · Pulling ${candidateRef(e)}`;
      if (!p || p.layers === 0) return base;
      if (p.total > 0) return `${base} — ${formatSize(p.current)} of ${formatSize(p.total)}`;
      return `${base} — ${p.layersDone} of ${p.layers} layers`;
    }
    case 'candidate_scan':
      return `Step 3 of 3 · Scanning ${candidateRef(e)}`;
    default:
      return '';
  }
}

/** Pull progress in percent, or null for an indeterminate bar. */
export function pullPercent(e: Evaluation): number | null {
  const p = e.progress;
  if (e.status !== 'running' || e.step !== 'pull' || !p || p.total <= 0) return null;
  return Math.min(100, Math.round((p.current / p.total) * 100));
}

/** A succeeded evaluation has no comparison once one of its scans was deleted. */
export function resultsLost(e: Evaluation): boolean {
  return e.status === 'succeeded' && !(e.wouldFix && e.wouldIntroduce);
}

/** One atomic announcement per step change, never per byte. */
export function liveStatus(e: Evaluation): string {
  if (e.status === 'queued') return 'Queued';
  if (e.status === 'failed') return `Evaluation of ${e.candidateTag} failed`;
  if (e.status === 'succeeded') {
    if (resultsLost(e)) return 'Results no longer available';
    return `Evaluation finished: would fix ${e.wouldFix?.total ?? 0}, would introduce ${e.wouldIntroduce?.total ?? 0}`;
  }
  switch (e.step) {
    case 'current_scan':
      return 'Step 1 of 3: scanning the current image';
    case 'pull':
      return `Step 2 of 3: pulling ${candidateRef(e)}`;
    case 'candidate_scan':
      return `Step 3 of 3: scanning ${candidateRef(e)}`;
    default:
      return '';
  }
}

/** "Evaluation of <tag> failed: <reason>" and the line under it, per the design's copy table. */
export function failureText(e: Evaluation): { reason: string; sub: string } {
  const err = e.error;
  if (!err) return { reason: '', sub: '' };
  const reg = e.registry || 'the registry';
  const ref = candidateRef(e);
  const pulling = e.step === 'pull';
  const sub = pulling ? 'Pulling failed, so the candidate wasn’t scanned.' : '';
  switch (err.code) {
    case 'not_found':
      return { reason: `${ref} wasn’t found on ${reg}.`, sub };
    case 'unauthorized':
      return {
        reason: `${reg} wouldn’t let the engine pull ${ref} without signing in. It may be private.`,
        sub,
      };
    case 'rate_limited':
      return { reason: `${reg} rate limit reached (429 Too Many Requests). Try again later.`, sub };
    case 'unreachable':
      return {
        reason: `the container engine couldn’t reach ${reg}. Check the host’s network and DNS.`,
        sub,
      };
    case 'no_space':
      return { reason: `the host ran out of disk space while pulling ${ref}.`, sub };
    case 'scan_failed': {
      const scanned = e.step === 'current_scan' ? currentRef(e) : ref;
      return { reason: `scanning ${scanned} failed: ${err.message}`, sub: '' };
    }
    case 'interrupted':
      return { reason: 'dctri restarted while this evaluation was running.', sub: '' };
    case 'user_deleted':
      return { reason: 'the user who started this evaluation was deleted.', sub: '' };
    case 'timed_out':
      return { reason: 'it took longer than an hour.', sub: '' };
    case 'failed':
      return { reason: pulling ? `pulling ${ref} failed: ${err.message}` : err.message, sub };
  }
}

/** "Pulled 187 MB", or "Already on this host · 142 MB" when nothing was downloaded. */
export function pulledLine(e: Evaluation): string {
  return e.downloaded
    ? `Pulled ${formatSize(e.pulledSize)}`
    : `Already on this host · ${formatSize(e.pulledSize)}`;
}

/** "Trivy DB 2026-12-19 on both scans", or both dates when they differ. */
export function dbLine(e: Evaluation): string {
  const day = (iso: string | null) => (iso ? iso.slice(0, 10) : 'unknown');
  const d = e.dbUpdatedAt;
  if (!d) return '';
  const cur = day(d.current);
  const cand = day(d.candidate);
  return cur === cand ? `Trivy DB ${cur} on both scans` : `Trivy DB ${cur} / ${cand}`;
}

/** A tag row's summary, "fixes 110 · adds 2". */
export function evaluatedSummary(e: Evaluation): string {
  if (resultsLost(e)) return 'results no longer available';
  return `fixes ${e.wouldFix?.total ?? 0} · adds ${e.wouldIntroduce?.total ?? 0}`;
}
