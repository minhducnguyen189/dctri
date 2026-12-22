import { ChangeDetectionStrategy, Component, computed, input, output, signal } from '@angular/core';
import { MatButton } from '@angular/material/button';

import { PullJob, isPullActive } from '../core/pulls/pulls.model';
import { StatusChip } from '../shared/status-chip/status-chip';
import { pullChip } from './pull-messages';

/** Rows a group shows before "Show N more". */
export const GROUP_ROWS = 10;
/** Rows each "Show N more" adds; ghcr.io repositories can list 10,000+ tags. */
export const MORE_ROWS = 200;

/** An evaluated tag's row: the evaluation to open and "fixes 110 · adds 2". */
export interface EvaluatedTag {
  id: string;
  summary: string;
}

/**
 * One group of candidate tags on the Upgrade tab (story 016): heading,
 * subtitle and count, then a table of tags with an Evaluate button each, or
 * for an evaluated tag its summary and a View button (story 017). Each row
 * also has Pull, and a chip for the tag's newest pull that reopens it
 * (story 020).
 * Shows GROUP_ROWS rows; each "Show N more" adds up to MORE_ROWS.
 */
@Component({
  selector: 'app-tag-group',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButton, StatusChip],
  template: `
    <div class="head">
      <h2 [id]="headingId()">{{ heading() }}</h2>
      <span class="sub">{{ subtitle() }}</span>
      <span class="count" [attr.aria-label]="countLabel()">{{ tags().length }}</span>
    </div>
    @if (tags().length === 0) {
      <p class="none">{{ emptyText() }}</p>
    } @else {
      <div class="card">
        <table [attr.aria-labelledby]="headingId()">
          <thead>
            <tr>
              <th scope="col">Tag</th>
              <th scope="col"><span class="sr-only">Pull</span></th>
              <th scope="col"><span class="sr-only">Actions</span></th>
            </tr>
          </thead>
          <tbody>
            @for (t of shown(); track t) {
              <tr>
                @let ev = evaluated().get(t);
                <td class="tag">
                  {{ t }}
                  @if (ev) {
                    <span class="done">{{ ev.summary }}</span>
                  }
                </td>
                @let pj = pulls().get(t);
                <td class="pst">
                  @if (pj) {
                    @let chip = chipFor(pj);
                    <button
                      type="button"
                      class="chipbtn"
                      [attr.aria-label]="chip.label + ' ' + t + ': show pull'"
                      (click)="showPull.emit(pj)"
                    >
                      <app-status-chip [tone]="chip.tone" [label]="chip.label" />
                    </button>
                  }
                </td>
                <td class="act">
                  <button
                    matButton
                    type="button"
                    class="stitched sm pull"
                    [attr.aria-label]="'Pull ' + t"
                    [aria-disabled]="isActive(pj) ? true : null"
                    [title]="isActive(pj) ? 'Already pulling' : ''"
                    (click)="isActive(pj) ? null : pull.emit(t)"
                  >
                    Pull
                  </button>
                  @if (ev) {
                    <button
                      matButton
                      type="button"
                      class="stitched sm"
                      [attr.aria-label]="'View evaluation of ' + t"
                      (click)="view.emit(ev.id)"
                    >
                      View
                    </button>
                  } @else {
                    <button
                      matButton
                      type="button"
                      class="stitched sm"
                      [attr.aria-label]="'Evaluate ' + t"
                      (click)="evaluate.emit(t)"
                    >
                      Evaluate
                    </button>
                  }
                </td>
              </tr>
            }
          </tbody>
        </table>
        @if (hidden() > 0) {
          <div class="more">
            <button matButton type="button" class="stitched sm" (click)="showMore()">
              Show {{ next() }} more
            </button>
          </div>
        }
      </div>
    }
  `,
  styles: `
    :host {
      display: block;
      margin-bottom: 18px;
    }
    .head {
      display: flex;
      align-items: baseline;
      gap: 8px;
      margin-bottom: 6px;
    }
    h2 {
      margin: 0;
      font-size: 15px;
      font-weight: 800;
    }
    .sub {
      color: var(--muted);
      font-size: 12.5px;
    }
    .count {
      margin-left: auto;
      min-width: 22px;
      padding: 0 7px;
      border-radius: 999px;
      background: var(--code);
      font-size: 12px;
      font-weight: 800;
      text-align: center;
      font-variant-numeric: tabular-nums;
    }
    .none {
      margin: 0 0 0 2px;
      color: var(--muted);
      font-size: 13px;
    }
    .card {
      padding: 4px 14px;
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
    table {
      width: 100%;
      border-collapse: collapse;
      font-size: 14px;
    }
    th,
    td {
      height: 44px;
      padding: 0 8px;
      text-align: left;
      vertical-align: middle;
      white-space: nowrap;
      border-bottom: 1.5px dashed var(--line);
    }
    th {
      height: 36px;
      color: var(--muted);
      font-size: 12px;
      font-weight: 800;
      text-transform: uppercase;
      letter-spacing: 0.04em;
      border-bottom-width: 2px;
    }
    tbody tr:last-child td {
      border-bottom: 0;
    }
    .tag {
      width: 100%;
      font-family: var(--font-mono);
      font-size: 13px;
      font-weight: 700;
    }
    .done {
      margin-left: 10px;
      color: var(--muted);
      font-family: var(--font-body);
      font-size: 12.5px;
      font-weight: 700;
    }
    .act {
      text-align: right;
    }
    .act .pull {
      margin-right: 6px;
    }
    .act .pull[aria-disabled='true'] {
      opacity: 0.45;
      box-shadow: none;
      cursor: not-allowed;
    }
    .pst {
      text-align: right;
    }
    .chipbtn {
      display: inline-flex;
      align-items: center;
      min-height: 32px;
      padding: 0;
      border: 0;
      border-radius: 999px;
      background: none;
      cursor: pointer;
    }
    .chipbtn:focus-visible {
      outline: 2px solid var(--ink);
      outline-offset: 2px;
    }

    .more {
      padding: 8px 0 10px;
      border-top: 1.5px dashed var(--line);
    }
    .sr-only {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip: rect(0 0 0 0);
      white-space: nowrap;
    }
  `,
})
export class TagGroup {
  private static next = 0;

  readonly heading = input.required<string>();
  readonly subtitle = input('');
  readonly tags = input.required<string[]>();
  readonly emptyText = input('None');
  /** Evaluated tags (story 017), by tag. */
  readonly evaluated = input<ReadonlyMap<string, EvaluatedTag>>(new Map());
  /** The newest pull of each tag (story 020), by tag. */
  readonly pulls = input<ReadonlyMap<string, PullJob>>(new Map());
  readonly evaluate = output<string>();
  readonly view = output<string>();
  /** Pull clicked on a tag. */
  readonly pull = output<string>();
  /** A tag's pull chip clicked: reopen that pull. */
  readonly showPull = output<PullJob>();

  protected readonly chipFor = pullChip;
  protected readonly isActive = isPullActive;

  readonly limit = signal(GROUP_ROWS);
  readonly shown = computed(() => this.tags().slice(0, this.limit()));
  readonly hidden = computed(() => this.tags().length - this.shown().length);
  readonly next = computed(() => Math.min(this.hidden(), MORE_ROWS));
  readonly countLabel = computed(
    () => `${this.tags().length} ${this.tags().length === 1 ? 'tag' : 'tags'}`,
  );
  protected readonly headingId = signal(`tag-group-${TagGroup.next++}`);

  showMore(): void {
    this.limit.update((n) => n + MORE_ROWS);
  }
}
