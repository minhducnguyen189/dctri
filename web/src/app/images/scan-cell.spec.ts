import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';

import { job } from '../core/scans/scans.fixtures';
import { ScanJob } from '../core/scans/scans.model';
import { ScanCell } from './scan-cell';

describe('ScanCell', () => {
  beforeEach(() => TestBed.configureTestingModule({ providers: [provideRouter([])] }));

  const NOW = new Date('2026-12-13T12:00:00.000Z');

  function render(j: ScanJob | undefined, expanded = false, summary?: ScanJob) {
    const fixture = TestBed.createComponent(ScanCell);
    fixture.componentRef.setInput('job', j);
    fixture.componentRef.setInput('summary', summary);
    fixture.componentRef.setInput('now', NOW);
    fixture.componentRef.setInput('expanded', expanded);
    fixture.componentRef.setInput('errorId', 'err-1');
    fixture.detectChanges();
    return { fixture, el: fixture.nativeElement as HTMLElement };
  }

  it('shows Not scanned without a job', () => {
    expect(render(undefined).el.textContent?.trim()).toBe('Not scanned');
  });

  it('shows Queued and Scanning…', () => {
    expect(render(job({ status: 'queued' })).el.textContent?.trim()).toBe('Queued');
    const running = render(job({ status: 'running' })).el;
    expect(running.textContent?.trim()).toBe('Scanning…');
    expect(running.querySelector('app-status-chip.run')).toBeTruthy();
  });

  it('shows the severity counts when succeeded', () => {
    const { el } = render(
      job({ status: 'succeeded', counts: { critical: 1, high: 0, medium: 0, low: 0, unknown: 0 } }),
    );
    expect([...el.querySelectorAll('.sev')].map((p) => p.textContent?.trim())).toEqual([
      'C 1',
      'H 0',
      'M 0',
      'L 0',
      'U 0',
    ]);
  });

  it('links the counts to the scan result page', () => {
    const { el } = render(
      job({
        status: 'succeeded',
        counts: { critical: 3, high: 18, medium: 41, low: 77, unknown: 2 },
      }),
    );
    const a = el.querySelector('a.counts-link')!;
    expect(a.getAttribute('href')).toBe('/scans/0190a000-0000-7000-8000-000000000001');
    expect(a.getAttribute('aria-label')).toBe(
      'View scan result: 3 critical, 18 high, 41 medium, 77 low, 2 unknown',
    );
    expect(a.querySelector('app-severity-counts')).not.toBeNull();
  });

  it('does not link a failed scan', () => {
    expect(render(job({ status: 'failed', error: 'boom' })).el.querySelector('a')).toBeNull();
  });

  it('shows a Scan failed button that carries the error and toggles', () => {
    const { fixture, el } = render(job({ status: 'failed', error: 'No such image' }));
    const btn = el.querySelector('button.failed') as HTMLButtonElement;
    expect(btn.textContent?.trim()).toBe('Scan failed');
    expect(btn.title).toBe('No such image');
    expect(btn.getAttribute('aria-expanded')).toBe('false');
    expect(btn.getAttribute('aria-controls')).toBe('err-1');
    let toggled = 0;
    fixture.componentInstance.toggleError.subscribe(() => toggled++);
    btn.click();
    expect(toggled).toBe(1);
    expect(
      render(job({ status: 'failed' }), true)
        .el.querySelector('button')
        ?.getAttribute('aria-expanded'),
    ).toBe('true');
  });

  describe('with a succeeded summary (story 013)', () => {
    const ok = job({
      id: 'ok-1',
      status: 'succeeded',
      finishedAt: '2026-12-13T10:00:00.000Z',
      counts: { critical: 3, high: 18, medium: 41, low: 77, unknown: 2 },
    });

    it('shows the counts and "scanned 2 h ago" (AC 1)', () => {
      const { el } = render(ok, false, ok);
      expect(el.querySelector('a.counts-link')?.getAttribute('href')).toBe('/scans/ok-1');
      const when = el.querySelector('time.when')!;
      expect(when.textContent?.trim()).toBe('scanned 2 h ago');
      expect(when.getAttribute('datetime')).toBe(ok.finishedAt);
      expect(el.querySelector('app-status-chip, button')).toBeNull();
    });

    it('keeps the counts while a rescan is queued or running', () => {
      const queued = render(job({ id: 'n', status: 'queued' }), false, ok).el;
      expect(queued.querySelector('a.counts-link')?.getAttribute('href')).toBe('/scans/ok-1');
      expect(queued.querySelector('.meta time.when')?.textContent?.trim()).toBe('scanned 2 h ago');
      expect(queued.querySelector('.meta app-status-chip')?.textContent?.trim()).toBe('Queued');
      const running = render(job({ id: 'n', status: 'running' }), false, ok).el;
      expect(running.querySelector('.meta app-status-chip.run')?.textContent?.trim()).toBe(
        'Scanning…',
      );
    });

    it('keeps the counts and shows a Rescan failed toggle when the rescan failed', () => {
      const { fixture, el } = render(job({ id: 'n', status: 'failed', error: 'boom' }), true, ok);
      expect(el.querySelector('a.counts-link')).not.toBeNull();
      const btn = el.querySelector('button.failed.sm') as HTMLButtonElement;
      expect(btn.textContent?.trim()).toBe('Rescan failed');
      expect(btn.title).toBe('boom');
      expect(btn.getAttribute('aria-expanded')).toBe('true');
      expect(btn.getAttribute('aria-controls')).toBe('err-1');
      let toggled = 0;
      fixture.componentInstance.toggleError.subscribe(() => toggled++);
      btn.click();
      expect(toggled).toBe(1);
    });

    it('updates the time when now moves on', () => {
      const { fixture, el } = render(ok, false, ok);
      fixture.componentRef.setInput('now', new Date('2026-12-16T12:00:00.000Z'));
      fixture.detectChanges();
      expect(el.querySelector('time.when')?.textContent?.trim()).toBe('scanned 3 d ago');
    });

    it('falls back to the newest job when it succeeded and no summary was given', () => {
      expect(render(ok).el.querySelector('time.when')?.textContent?.trim()).toBe('scanned 2 h ago');
    });
  });
});
