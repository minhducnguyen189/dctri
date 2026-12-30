import { DOCUMENT, DestroyRef, Injectable, inject, signal } from '@angular/core';

export type Theme = 'light' | 'dark' | 'auto';

/** The localStorage key; public/theme.js reads it too, before the app starts. */
export const THEME_KEY = 'dctri-theme';

const parse = (v: string | null): Theme => (v === 'light' || v === 'dark' ? v : 'auto');

/**
 * The colour theme, saved per browser. Light and Dark set data-theme on
 * <html>; Auto removes it, so the styles follow the system by themselves.
 * Other tabs follow a change through the storage event.
 */
@Injectable({ providedIn: 'root' })
export class ThemeService {
  private readonly document = inject(DOCUMENT);
  private readonly current = signal<Theme>(this.read());
  readonly theme = this.current.asReadonly();

  constructor() {
    this.apply(this.current());
    const onStorage = (e: StorageEvent) => {
      // A null key means the whole storage was cleared.
      if (e.key === THEME_KEY || e.key === null) this.apply(parse(e.newValue));
    };
    const view = this.document.defaultView;
    view?.addEventListener('storage', onStorage);
    inject(DestroyRef).onDestroy(() => view?.removeEventListener('storage', onStorage));
  }

  set(theme: Theme): void {
    this.apply(theme);
    try {
      if (theme === 'auto') localStorage.removeItem(THEME_KEY);
      else localStorage.setItem(THEME_KEY, theme);
    } catch {
      // Storage is blocked or full: the choice lasts until a reload.
    }
  }

  private apply(theme: Theme): void {
    this.current.set(theme);
    const root = this.document.documentElement;
    if (theme === 'auto') root.removeAttribute('data-theme');
    else root.setAttribute('data-theme', theme);
  }

  private read(): Theme {
    try {
      return parse(localStorage.getItem(THEME_KEY));
    } catch {
      return 'auto';
    }
  }
}
