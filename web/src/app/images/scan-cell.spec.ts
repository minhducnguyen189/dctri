import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';

import { job } from '../core/scans/scans.fixtures';
import { ScanJob } from '../core/scans/scans.model';
import { ScanCell } from './scan-cell';

describe('ScanCell', () => {
  beforeEach(() => TestBed.configureTestingModule({ providers: [provideRouter([])] }));

  function render(j: ScanJob | undefined, expanded = false) {
    const fixture = TestBed.createComponent(ScanCell);
    fixture.componentRef.setInput('job', j);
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
});
