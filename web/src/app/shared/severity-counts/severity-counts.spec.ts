import { TestBed } from '@angular/core/testing';

import { SeverityCounts, countsText } from './severity-counts';

describe('SeverityCounts', () => {
  const counts = { critical: 0, high: 2, medium: 5, low: 1, unknown: 0 };

  function render(scannedAt: string | null = null) {
    const fixture = TestBed.createComponent(SeverityCounts);
    fixture.componentRef.setInput('counts', counts);
    fixture.componentRef.setInput('scannedAt', scannedAt);
    fixture.detectChanges();
    return fixture.nativeElement as HTMLElement;
  }

  it('renders C H M L U in order', () => {
    const pills = [...render().querySelectorAll('.sev')].map((e) => e.textContent?.trim());
    expect(pills).toEqual(['C 0', 'H 2', 'M 5', 'L 1', 'U 0']);
  });

  it('outlines zero counts instead of filling them', () => {
    const zero = [...render().querySelectorAll('.sev.zero')].map((e) => e.textContent?.trim());
    expect(zero).toEqual(['C 0', 'U 0']);
  });

  it('gives screen readers one sentence and hides the pills', () => {
    const el = render();
    expect(el.querySelector('.sr-only')?.textContent).toBe(
      '0 critical, 2 high, 5 medium, 1 low, 0 unknown',
    );
    expect(
      [...el.querySelectorAll('.sev')].every((p) => p.getAttribute('aria-hidden') === 'true'),
    ).toBe(true);
    expect(countsText(counts)).toBe('0 critical, 2 high, 5 medium, 1 low, 0 unknown');
  });

  it('keeps the screen-reader sentence visually hidden', () => {
    const sr = render().querySelector('.sr-only') as HTMLElement;
    expect(getComputedStyle(sr).position).toBe('absolute');
    expect(getComputedStyle(sr).width).toBe('1px');
  });

  it('titles the group with the scan time when given', () => {
    expect(render().getAttribute('title')).toBeNull();
    expect(render('2026-12-12T10:15:00Z').getAttribute('title')).toMatch(
      /^Scanned 2026-12-12 \d\d:15$/,
    );
  });
});
