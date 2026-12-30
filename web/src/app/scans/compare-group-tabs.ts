import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';

import { CompareGroupKey } from '../core/scans/scans.model';

const KEYS: readonly CompareGroupKey[] = ['fixed', 'new', 'still'];

/**
 * Picks the group of a comparison the CVE list shows: three toggle buttons,
 * each with its size. Exactly one is pressed; an empty group can be pressed
 * too, to see that it is empty.
 */
@Component({
  selector: 'app-compare-group-tabs',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { role: 'group', 'aria-label': 'CVEs to list' },
  template: `
    @for (t of tabs(); track t.key) {
      <button
        type="button"
        [attr.aria-label]="t.label + ': ' + t.total"
        [attr.aria-pressed]="t.key === selected()"
        (click)="select.emit(t.key)"
      >
        <span class="lbl">{{ t.label }}</span>&ngsp;<b>{{ t.total }}</b>
      </button>
    }
  `,
  styles: `
    :host {
      display: flex;
      flex-wrap: wrap;
      gap: 8px;
    }
    button {
      display: inline-flex;
      align-items: center;
      gap: 8px;
      min-width: 0;
      min-height: 44px;
      padding: 6px 14px;
      border: 0;
      border-radius: 10px;
      background: transparent;
      color: var(--ink);
      font: inherit;
      font-size: 13.5px;
      font-weight: 800;
      text-align: left;
      cursor: pointer;
      outline: 1.5px dashed var(--line);
      outline-offset: -4px;
    }
    button:hover {
      background: var(--input);
    }
    button[aria-pressed='true'] {
      background: var(--yellow);
      color: var(--ink-fixed);
      outline-color: rgba(43, 36, 32, 0.4);
    }
    button:focus-visible {
      box-shadow:
        0 0 0 2px var(--bg),
        0 0 0 4px var(--ink);
    }
    .lbl {
      min-width: 0;
      overflow-wrap: anywhere;
    }
    b {
      font-variant-numeric: tabular-nums;
    }
  `,
})
export class CompareGroupTabs {
  readonly labels = input.required<Readonly<Record<CompareGroupKey, string>>>();
  readonly totals = input.required<Readonly<Record<CompareGroupKey, number>>>();
  readonly selected = input.required<CompareGroupKey>();
  readonly select = output<CompareGroupKey>();

  readonly tabs = computed(() =>
    KEYS.map((key) => ({ key, label: this.labels()[key], total: this.totals()[key] })),
  );
}
