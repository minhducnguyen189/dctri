import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { MatButton } from '@angular/material/button';

/**
 * The bar above a table with checkboxes: how many rows are ticked, the actions
 * for them (projected), and Clear. With nothing ticked it shows a hint in the
 * same space, so the first tick doesn't push the table down under the pointer.
 */
@Component({
  selector: 'app-selection-bar',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButton],
  host: { role: 'group', '[attr.aria-label]': 'label()', '[class.on]': 'count() > 0' },
  template: `
    <span class="text" aria-live="polite" aria-atomic="true">{{ text() }}</span>
    @if (count() > 0) {
      <ng-content />
      <button matButton type="button" class="stitched sm clear-selection" (click)="cleared.emit()">
        Clear
      </button>
    }
  `,
  styles: `
    :host {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 8px 10px;
      min-height: 48px;
      margin-bottom: 10px;
      padding: 4px 14px;
      box-sizing: border-box;
      border: 1.5px solid transparent;
      border-radius: var(--radius-md);
      color: var(--muted);
      font-size: 13px;
    }
    :host(.on) {
      position: sticky;
      top: 0;
      z-index: 2;
      border-color: var(--line);
      background: var(--card);
      color: var(--ink);
      font-weight: 700;
    }
    .text {
      margin-right: 6px;
      font-variant-numeric: tabular-nums;
    }
  `,
})
export class SelectionBar {
  /** What a row is, singular: "image". */
  readonly noun = input.required<string>();
  readonly count = input.required<number>();
  /** Shown while nothing is ticked. */
  readonly hint = input.required<string>();
  readonly cleared = output();

  protected readonly label = computed(() => `Selected ${this.noun()}s`);
  protected readonly text = computed(() => {
    const n = this.count();
    return n === 0 ? this.hint() : `${n} ${this.noun()}${n === 1 ? '' : 's'} selected`;
  });
}
