import { TestBed } from '@angular/core/testing';

import { ThemeSwitch } from './theme-switch';

describe('ThemeSwitch', () => {
  afterEach(() => {
    localStorage.clear();
    document.documentElement.removeAttribute('data-theme');
  });

  it('marks the current theme and switches on click', () => {
    localStorage.clear();
    const f = TestBed.createComponent(ThemeSwitch);
    f.detectChanges();
    const buttons = [
      ...(f.nativeElement as HTMLElement).querySelectorAll<HTMLButtonElement>('button'),
    ];
    const pressed = () => buttons.map((b) => b.getAttribute('aria-pressed'));
    expect(buttons.map((b) => b.getAttribute('aria-label'))).toEqual([
      'Light theme',
      'Dark theme',
      'Auto theme (follows your system)',
    ]);
    expect(pressed()).toEqual(['false', 'false', 'true']);
    buttons[1].click();
    f.detectChanges();
    expect(pressed()).toEqual(['false', 'true', 'false']);
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark');
  });
});
