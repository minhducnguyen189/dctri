import { evaluation, succeeded } from '../core/evaluations/evaluations.fixtures';
import { Evaluation, EvaluationErrorCode } from '../core/evaluations/evaluations.model';
import {
  dbLine,
  evaluatedSummary,
  failureText,
  liveStatus,
  pullPercent,
  pulledLine,
  stepLine,
  stepViews,
} from './evaluate-messages';

const now = new Date('2026-12-20T10:20:00.000Z');
const pulling = (p: Evaluation['progress']) =>
  evaluation({ status: 'running', step: 'pull', progress: p });
const failed = (code: EvaluationErrorCode, message = '', over: Partial<Evaluation> = {}) =>
  evaluation({ status: 'failed', step: 'pull', error: { code, message }, ...over });

describe('evaluate messages', () => {
  it('stepLine covers queued and every step', () => {
    expect(stepLine(evaluation({ blockedBy: '1.25.5' }))).toBe(
      'Waiting for the evaluation of 1.25.5 to finish',
    );
    expect(stepLine(evaluation())).toBe('Waiting to start');
    expect(stepLine(evaluation({ status: 'running', step: 'current_scan' }))).toBe(
      'Step 1 of 3 · Scanning the current image, nginx:1.25.3',
    );
    expect(stepLine(pulling(null))).toBe('Step 2 of 3 · Pulling nginx:1.27.3');
    expect(
      stepLine(pulling({ current: 112_000_000, total: 187_000_000, layers: 7, layersDone: 3 })),
    ).toBe('Step 2 of 3 · Pulling nginx:1.27.3 — 112 MB of 187 MB');
    expect(stepLine(pulling({ current: 0, total: 0, layers: 7, layersDone: 4 }))).toBe(
      'Step 2 of 3 · Pulling nginx:1.27.3 — 4 of 7 layers',
    );
    expect(stepLine(evaluation({ status: 'running', step: 'candidate_scan' }))).toBe(
      'Step 3 of 3 · Scanning nginx:1.27.3',
    );
  });

  it('pullPercent is null without byte totals', () => {
    expect(pullPercent(pulling({ current: 50, total: 200, layers: 2, layersDone: 0 }))).toBe(25);
    expect(pullPercent(pulling({ current: 0, total: 0, layers: 2, layersDone: 1 }))).toBeNull();
    expect(pullPercent(evaluation())).toBeNull();
  });

  it('stepViews marks done, now and failed steps with notes', () => {
    const run = stepViews(evaluation({ status: 'running', step: 'current_scan' }), now);
    expect(run.map((s) => s.state)).toEqual(['now', 'pending', 'pending']);
    expect(run[0].note).toBe('no scan from the last 24 hours');
    const done = stepViews(succeeded(), now);
    expect(done.map((s) => s.state)).toEqual(['done', 'done', 'done']);
    expect(done[0].note).toBe('reused scan from 3 h ago');
    expect(done[1].note).toBe('187 MB');
    const fresh = stepViews(succeeded({ currentScanReused: false }), now);
    expect(fresh[0].note).toBe('scanned just now');
    expect(stepViews(failed('not_found'), now).map((s) => s.state)).toEqual([
      'done',
      'fail',
      'pending',
    ]);
    expect(stepViews(evaluation(), now).every((s) => s.state === 'pending')).toBe(true);
  });

  it('failureText follows the copy table', () => {
    const sub = 'Pulling failed, so the candidate wasn’t scanned.';
    expect(failureText(failed('not_found'))).toEqual({
      reason: 'nginx:1.27.3 wasn’t found on Docker Hub.',
      sub,
    });
    expect(failureText(failed('unauthorized')).reason).toBe(
      'Docker Hub wouldn’t let the engine pull nginx:1.27.3 without signing in. It may be private.',
    );
    expect(failureText(failed('rate_limited')).reason).toBe(
      'Docker Hub rate limit reached (429 Too Many Requests). Try again later.',
    );
    expect(failureText(failed('unreachable')).reason).toBe(
      'the container engine couldn’t reach Docker Hub. Check the host’s network and DNS.',
    );
    expect(failureText(failed('no_space')).reason).toBe(
      'the host ran out of disk space while pulling nginx:1.27.3.',
    );
    expect(failureText(failed('failed', 'boom'))).toEqual({
      reason: 'pulling nginx:1.27.3 failed: boom',
      sub,
    });
    expect(
      failureText(failed('scan_failed', 'trivy exited 1', { step: 'candidate_scan' })),
    ).toEqual({
      reason: 'scanning nginx:1.27.3 failed: trivy exited 1',
      sub: '',
    });
    expect(failureText(failed('scan_failed', 'x', { step: 'current_scan' })).reason).toBe(
      'scanning nginx:1.25.3 failed: x',
    );
    expect(failureText(failed('interrupted', '', { step: 'candidate_scan' })).reason).toBe(
      'dctri restarted while this evaluation was running.',
    );
  });

  it('result lines', () => {
    expect(pulledLine(succeeded())).toBe('Pulled 187 MB');
    expect(pulledLine(succeeded({ downloaded: false, pulledSize: 142_000_000 }))).toBe(
      'Already on this host · 142 MB',
    );
    expect(dbLine(succeeded())).toBe('Trivy DB 2026-12-19 on both scans');
    expect(
      dbLine(
        succeeded({
          dbUpdatedAt: { current: '2026-12-18T00:00:00Z', candidate: '2026-12-19T00:00:00Z' },
        }),
      ),
    ).toBe('Trivy DB 2026-12-18 / 2026-12-19');
    expect(evaluatedSummary(succeeded())).toBe('fixes 110 · adds 2');
    // A compared scan was deleted: never report that as nothing fixed.
    expect(evaluatedSummary(succeeded({ wouldFix: null, wouldIntroduce: null }))).toBe(
      'results no longer available',
    );
  });

  it('liveStatus announces steps, not bytes', () => {
    expect(liveStatus(pulling({ current: 1, total: 9, layers: 1, layersDone: 0 }))).toBe(
      'Step 2 of 3: pulling nginx:1.27.3',
    );
    expect(liveStatus(succeeded())).toBe('Evaluation finished: would fix 110, would introduce 2');
    expect(liveStatus(failed('not_found'))).toBe('Evaluation of 1.27.3 failed');
  });
});
