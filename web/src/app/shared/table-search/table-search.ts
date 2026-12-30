import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  model,
  viewChild,
} from '@angular/core';
import { MatButton } from '@angular/material/button';

import { SearchBox } from './search-box';

/**
 * A table's search: the box, "3 of 24 users" while searching, and a message
 * with Clear search when nothing matches. The page filters its own rows and
 * leaves the table out when none are left; this stays, so the box keeps focus.
 */
@Component({
  selector: 'app-table-search',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButton, SearchBox],
  template: `
    <div class="bar">
      <app-search-box [label]="label()" [placeholder]="placeholder()" [(query)]="query" />
      <span class="count" aria-live="polite" aria-atomic="true">{{ countText() }}</span>
    </div>
    @if (noMatch()) {
      <div class="no-match" [class.card]="!plain()">
        <p class="title">No {{ noun() }}s match “{{ query().trim() }}”.</p>
        <p class="hint">Check the spelling, or search for part of the word.</p>
        <button matButton type="button" class="stitched clear" (click)="clear()">
          Clear search
        </button>
      </div>
    }
  `,
  styles: `
    :host {
      display: block;
      margin: 14px 0 10px;
    }
    .bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 6px 14px;
    }
    .count {
      margin-left: auto;
      color: var(--muted);
      font-size: 13px;
      font-weight: 700;
      font-variant-numeric: tabular-nums;
    }
    .no-match {
      margin-top: 10px;
      padding: 26px 24px;
      text-align: center;
    }
    .card {
      background-color: var(--card);
      background-image: var(--felt);
      background-size: 3px 3px;
      border-radius: var(--radius-md);
      outline: 1.5px dashed var(--stitch);
      outline-offset: -7px;
      box-shadow:
        0 2px 0 rgba(43, 36, 32, 0.12),
        0 8px 18px rgba(43, 36, 32, 0.16);
    }
    .title {
      margin: 0 0 4px;
      font-size: 16px;
      font-weight: 800;
      overflow-wrap: anywhere;
    }
    .hint {
      margin: 6px 0 12px;
      color: var(--muted);
    }
  `,
})
export class TableSearch {
  readonly label = input.required<string>();
  readonly placeholder = input('');
  /** What a row is, singular: "user". */
  readonly noun = input.required<string>();
  /** Rows that match, and rows there are. */
  readonly shown = input.required<number>();
  readonly total = input.required<number>();
  /** Shown instead of the count while the matches aren't known yet. */
  readonly pending = input('');
  /** No card around the no-match message: the table is already in one. */
  readonly plain = input(false);
  readonly query = model('');

  private readonly box = viewChild.required(SearchBox);
  private readonly searching = computed(() => this.query().trim() !== '');

  protected readonly noMatch = computed(
    () => this.searching() && !this.pending() && this.shown() === 0,
  );
  protected readonly countText = computed(() => {
    if (!this.searching()) return '';
    const n = this.total();
    return this.pending() || `${this.shown()} of ${n} ${this.noun()}${n === 1 ? '' : 's'}`;
  });

  protected clear(): void {
    this.box().clear();
  }
}
