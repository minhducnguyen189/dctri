import { TestBed } from '@angular/core/testing';

import { THEME_KEY, ThemeService } from './theme.service';

describe('ThemeService', () => {
  const attr = () => document.documentElement.getAttribute('data-theme');

  beforeEach(() => localStorage.clear());
  afterEach(() => {
    vi.restoreAllMocks();
    localStorage.clear();
    document.documentElement.removeAttribute('data-theme');
  });

  it('is Auto by default, also for an unknown saved value', () => {
    localStorage.setItem(THEME_KEY, 'purple');
    expect(TestBed.inject(ThemeService).theme()).toBe('auto');
    expect(attr()).toBeNull();
  });

  it('restores the saved theme', () => {
    localStorage.setItem(THEME_KEY, 'dark');
    expect(TestBed.inject(ThemeService).theme()).toBe('dark');
    expect(attr()).toBe('dark');
  });

  it('applies and saves a choice, and Auto clears it', () => {
    const s = TestBed.inject(ThemeService);
    s.set('light');
    expect([s.theme(), attr(), localStorage.getItem(THEME_KEY)]).toEqual([
      'light',
      'light',
      'light',
    ]);
    s.set('auto');
    expect([s.theme(), attr(), localStorage.getItem(THEME_KEY)]).toEqual(['auto', null, null]);
  });

  it('follows a change in another tab, and ignores other keys', () => {
    const s = TestBed.inject(ThemeService);
    window.dispatchEvent(new StorageEvent('storage', { key: 'other', newValue: 'dark' }));
    expect(s.theme()).toBe('auto');
    window.dispatchEvent(new StorageEvent('storage', { key: THEME_KEY, newValue: 'dark' }));
    expect([s.theme(), attr()]).toEqual(['dark', 'dark']);
    window.dispatchEvent(new StorageEvent('storage', { key: THEME_KEY, newValue: null }));
    expect([s.theme(), attr()]).toEqual(['auto', null]);
  });

  it('still switches when storage is blocked', () => {
    const blocked = () => {
      throw new DOMException('blocked', 'SecurityError');
    };
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(blocked);
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(blocked);
    const s = TestBed.inject(ThemeService);
    expect(s.theme()).toBe('auto');
    s.set('dark');
    expect([s.theme(), attr()]).toEqual(['dark', 'dark']);
  });
});
