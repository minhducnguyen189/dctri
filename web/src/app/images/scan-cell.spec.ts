import { TestBed } from '@angular/core/testing';

import { job } from '../core/scans/scans.fixtures';
import { ScanJob } from '../core/scans/scans.model';
import { ScanCell } from './scan-cell';

describe('ScanCell', () => {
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
