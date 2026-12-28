import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';

import {
  CANDIDATE_SCAN,
  CURRENT_SCAN,
  evaluation,
  succeeded,
} from '../core/evaluations/evaluations.fixtures';
import { Evaluation } from '../core/evaluations/evaluations.model';
import { EvaluationPanel } from './evaluation-panel';

describe('EvaluationPanel', () => {
  const now = new Date('2026-12-20T10:23:40.000Z');

  function render(e: Evaluation, stale = false) {
    TestBed.configureTestingModule({ providers: [provideRouter([])] });
    const f = TestBed.createComponent(EvaluationPanel);
    f.componentRef.setInput('evaluation', e);
    f.componentRef.setInput('now', now);
    f.componentRef.setInput('stale', stale);
    f.detectChanges();
    return f;
  }
  const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim();

  it('shows the step line, a determinate bar and the stepper while pulling', () => {
    const f = render(
      evaluation({
        status: 'running',
        step: 'pull',
        currentScanReused: true,
        progress: { current: 112_000_000, total: 187_000_000, layers: 7, layersDone: 3 },
      }),
    );
    const el = f.nativeElement as HTMLElement;
    expect(text(el.querySelector('h2'))).toBe('Evaluating 1.27.3');
    expect(text(el.querySelector('.line'))).toBe(
      'Step 2 of 3 · Pulling nginx:1.27.3 — 112 MB of 187 MB',
    );
    const bar = el.querySelector('[role=progressbar]')!;
    expect(bar.getAttribute('aria-valuenow')).toBe('60');
    const steps = [...el.querySelectorAll('ol.steps li')];
    expect(steps.map((s) => s.className)).toEqual(['done', 'now', 'pending']);
    expect(steps[1].getAttribute('aria-current')).toBe('step');
    expect(text(el.querySelector('[role=status]'))).toBe('Step 2 of 3: pulling nginx:1.27.3');
  });

  it('shows the waiting line while queued, with no progressbar', () => {
    const el = render(evaluation({ blockedBy: '1.25.5' })).nativeElement as HTMLElement;
    expect(text(el.querySelector('.line'))).toBe('Waiting for the evaluation of 1.25.5 to finish');
    expect(el.querySelector('[role=progressbar]')).toBeNull();
  });

  it('shows the result: meta line, three groups and the pressed group rows', () => {
    const f = render(succeeded());
    const el = f.nativeElement as HTMLElement;
    expect(text(el.querySelector('h2'))).toBe('1.25.3 to 1.27.3');
    expect(text(el.querySelector('.meta'))).toBe(
      'Pulled 187 MB · evaluated 2 min ago · Trivy DB 2026-12-19 on both scans',
    );
    const cards = [...el.querySelectorAll<HTMLButtonElement>('button[appCompareGroup]')];
    expect(cards.map((c) => c.getAttribute('aria-pressed'))).toEqual(['true', 'false', 'false']);
    expect(el.querySelectorAll('tbody tr').length).toBe(2);
    expect(text(el.querySelector('.foot .muted'))).toBe('Showing 2 of 110');
    const link = el.querySelector<HTMLAnchorElement>('.foot a')!;
    expect(link.getAttribute('href')).toBe(`/scans/compare?a=${CURRENT_SCAN}&b=${CANDIDATE_SCAN}`);

    cards[1].click();
    f.detectChanges();
    expect(el.querySelectorAll('tbody tr').length).toBe(1);
    expect(text(el.querySelector('tbody td.cve'))).toBe('CVE-2026-1102');
  });

  it('says the results are gone when a compared scan was deleted', () => {
    const el = render(
      succeeded({ currentScanId: null, wouldFix: null, wouldIntroduce: null, stillPresent: null }),
    ).nativeElement as HTMLElement;
    expect(text(el.querySelector('.lost'))).toBe(
      'Results no longer available: a scan this evaluation compared was deleted. Re-evaluate to compare again.',
    );
    expect(text(el.querySelector('[role=status]'))).toBe('Results no longer available');
  });

  it('emits Re-evaluate and Close', () => {
    const f = render(succeeded());
    const got: string[] = [];
    f.componentInstance.reevaluate.subscribe((t) => got.push(`re:${t}`));
    f.componentInstance.closed.subscribe(() => got.push('close'));
    const buttons = [
      ...(f.nativeElement as HTMLElement).querySelectorAll<HTMLButtonElement>('.acts button'),
    ];
    buttons.forEach((b) => b.click());
    expect(got).toEqual(['re:1.27.3', 'close']);
  });

  it('shows a pull failure with Try again and Dismiss, and no scan link', () => {
    const f = render(
      evaluation({
        status: 'failed',
        step: 'pull',
        currentScanId: CURRENT_SCAN,
        error: { code: 'not_found', message: 'manifest unknown' },
      }),
    );
    const el = f.nativeElement as HTMLElement;
    const alert = el.querySelector('[role=alert]')!;
    expect(text(alert)).toContain(
      'Evaluation of 1.27.3 failed: nginx:1.27.3 wasn’t found on Docker Hub.',
    );
    expect(text(alert)).toContain('Pulling failed, so the candidate wasn’t scanned.');
    expect(alert.querySelector('a')).toBeNull();
    expect([...el.querySelectorAll('ol.steps li')].map((s) => s.className)).toEqual([
      'done',
      'fail',
      'pending',
    ]);
    const got: string[] = [];
    f.componentInstance.retry.subscribe((t) => got.push(t));
    alert.querySelector<HTMLButtonElement>('button')!.click();
    expect(got).toEqual(['1.27.3']);
  });

  it('links a failed scan', () => {
    const el = render(
      evaluation({
        status: 'failed',
        step: 'candidate_scan',
        failedScanId: CANDIDATE_SCAN,
        error: { code: 'scan_failed', message: 'trivy exited 1' },
      }),
    ).nativeElement as HTMLElement;
    expect(el.querySelector('[role=alert] a')?.getAttribute('href')).toBe(
      `/scans/${CANDIDATE_SCAN}`,
    );
  });

  it('says so when a poll failed', () => {
    const el = render(evaluation(), true).nativeElement as HTMLElement;
    expect(text(el.querySelector('.stale'))).toBe('Couldn’t refresh — retrying');
  });
});
