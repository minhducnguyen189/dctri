import { TestBed } from '@angular/core/testing';

import { ChipTone, StatusChip } from './status-chip';

describe('StatusChip', () => {
  function render(tone: ChipTone, label: string) {
    const fixture = TestBed.createComponent(StatusChip);
    fixture.componentRef.setInput('tone', tone);
    fixture.componentRef.setInput('label', label);
    fixture.detectChanges();
    return fixture.nativeElement as HTMLElement;
  }

  it('renders label text, not color only', () => {
    for (const [tone, label] of [['ok', 'OK'], ['warn', 'Not reachable'], ['bad', 'Error'], ['neutral', 'Unknown']] as const) {
      const el = render(tone, label);
      expect(el.textContent?.trim()).toBe(label);
      expect(el.classList.contains(tone)).toBe(true);
    }
  });

  it('adds a decorative icon for ok, warn and bad tones only', () => {
    expect(render('ok', 'OK').querySelector('svg[aria-hidden="true"]')).toBeTruthy();
    expect(render('warn', 'Not reachable').querySelector('svg[aria-hidden="true"]')).toBeTruthy();
    expect(render('bad', 'Error').querySelector('svg[aria-hidden="true"]')).toBeTruthy();
    expect(render('neutral', 'Unknown').querySelector('svg')).toBeNull();
  });

  it('shows a decorative dot for the run tone', () => {
    const el = render('run', 'Scanning…');
    expect(el.classList.contains('run')).toBe(true);
    expect(el.querySelector('.dot[aria-hidden="true"]')).toBeTruthy();
    expect(el.textContent?.trim()).toBe('Scanning…');
  });
});
