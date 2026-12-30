import { ChangeDetectionStrategy, Component, inject } from '@angular/core';

import { Theme, ThemeService } from '../../core/theme/theme.service';

const OPTIONS: readonly { theme: Theme; label: string; path: string }[] = [
  {
    theme: 'light',
    label: 'Light theme',
    path: 'M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM12 2v2.5M12 19.5V22M2 12h2.5M19.5 12H22M4.9 4.9l1.8 1.8M17.3 17.3l1.8 1.8M4.9 19.1l1.8-1.8M17.3 6.7l1.8-1.8',
  },
  {
    theme: 'dark',
    label: 'Dark theme',
    path: 'M20 14.5A8.5 8.5 0 0 1 9.5 4a8.5 8.5 0 1 0 10.5 10.5z',
  },
  {
    theme: 'auto',
    label: 'Auto theme (follows your system)',
    path: 'M5 4h14a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2zM8 20h8M12 16v4',
  },
];

/** Light, Dark or Auto: three toggle buttons, exactly one pressed. */
@Component({
  selector: 'app-theme-switch',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { role: 'group', 'aria-label': 'Theme' },
  template: `
    @for (o of options; track o.theme) {
      <button
        type="button"
        [attr.aria-label]="o.label"
        [title]="o.label"
        [attr.aria-pressed]="o.theme === theme()"
        (click)="choose(o.theme)"
      >
        <svg
          width="18"
          height="18"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
          aria-hidden="true"
        >
          <path [attr.d]="o.path" />
        </svg>
      </button>
    }
  `,
  styles: `
    :host {
      display: inline-flex;
      flex: none;
      padding: 4px;
      border-radius: 12px;
      background: var(--card);
      outline: 1.5px dashed var(--stitch);
      outline-offset: -2px;
    }
    button {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: 40px;
      height: 36px;
      padding: 0;
      border: 0;
      border-radius: 9px;
      background: transparent;
      color: var(--muted);
      cursor: pointer;
    }
    button:hover {
      color: var(--ink);
    }
    button[aria-pressed='true'] {
      background: var(--yellow);
      color: var(--ink-fixed);
    }
  `,
})
export class ThemeSwitch {
  private readonly service = inject(ThemeService);
  protected readonly theme = this.service.theme;
  protected readonly options = OPTIONS;

  protected choose(theme: Theme): void {
    this.service.set(theme);
  }
}
