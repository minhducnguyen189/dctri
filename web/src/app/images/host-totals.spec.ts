import { TestBed } from '@angular/core/testing';

import { HostTotals } from './host-totals';
import { HostTotalsData } from './image-rows';

describe('HostTotals', () => {
  function render(t: HostTotalsData | null) {
    const fixture = TestBed.createComponent(HostTotals);
    fixture.componentRef.setInput('totals', t);
    fixture.detectChanges();
    return fixture.nativeElement as HTMLElement;
  }
  const squash = (s: string | null | undefined) => s?.replace(/\s+/g, ' ').trim();

  it('shows images scanned / total and the CRITICAL and HIGH totals (AC 4)', () => {
    const el = render({ images: 14, scanned: 12, critical: 4, high: 27 });
    expect(el.getAttribute('role')).toBe('region');
    expect(el.getAttribute('aria-label')).toBe('Host totals');
    expect(el.getAttribute('aria-busy')).toBeNull();
    const tiles = [...el.querySelectorAll('dl.tile')];
    expect(tiles.map((d) => squash(d.querySelector('dt')?.textContent))).toEqual([
      'Images scanned',
      'CRITICAL',
      'HIGH',
    ]);
    expect(squash(tiles[0].querySelector('.of')?.textContent)).toBe('/ 14');
    expect(tiles[0].querySelector('b')?.firstChild?.textContent?.trim()).toBe('12');
    expect(tiles[0].querySelector<HTMLElement>('.bar i')?.style.width).toBe('86%');
    expect(tiles.slice(1).map((d) => d.querySelector('b')?.textContent)).toEqual(['4', '27']);
    expect(squash(tiles[1].querySelector('.cap')?.textContent)).toBe('across latest scans');
  });

  it('mutes a zero total', () => {
    const tiles = render({ images: 2, scanned: 1, critical: 0, high: 3 }).querySelectorAll('dl');
    expect(tiles[1].classList).toContain('zero');
    expect(tiles[2].classList).not.toContain('zero');
  });

  it('has an empty bar for an empty host', () => {
    const el = render({ images: 0, scanned: 0, critical: 0, high: 0 });
    expect(el.querySelector<HTMLElement>('.bar i')?.style.width).toBe('0%');
  });

  it('renders a skeleton while loading', () => {
    const el = render(null);
    expect(el.getAttribute('aria-busy')).toBe('true');
    expect(el.querySelectorAll('.skel').length).toBe(4);
    expect(el.querySelector('b')).toBeNull();
  });
});
