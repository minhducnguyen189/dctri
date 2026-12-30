import { ChangeDetectionStrategy, Component, computed, input, output, signal } from '@angular/core';
import { MatButton } from '@angular/material/button';

import { Evaluation } from '../core/evaluations/evaluations.model';
import { relativeTime } from '../scans/scan-time';
import { SeverityCounts } from '../shared/severity-counts/severity-counts';
import { StatusChip } from '../shared/status-chip/status-chip';
import { matchesQuery } from '../shared/table-search/matches-query';
import { TableSearch } from '../shared/table-search/table-search';

/**
 * The Upgrade tab's "Evaluated tags" list (story 017 AC 5): the newest
 * evaluation per candidate tag with its stored counts. Nothing is rescanned.
 */
@Component({
  selector: 'app-evaluated-tags',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButton, SeverityCounts, StatusChip, TableSearch],
  template: `
    <div class="head">
      <h2 id="evaluated-heading">Evaluated tags</h2>
      <span class="sub"
        >against current <code>{{ currentTag() }}</code></span
      >
      <span class="count" [attr.aria-label]="evaluations().length + ' evaluated'">{{
        evaluations().length
      }}</span>
    </div>
    <app-table-search
      label="Search evaluated tags"
      noun="tag"
      [(query)]="query"
      [shown]="rows().length"
      [total]="evaluations().length"
    />
    @if (rows().length) {
      <div class="card">
        <table aria-labelledby="evaluated-heading">
          <thead>
            <tr>
              <th scope="col">Tag</th>
              <th scope="col">Would fix</th>
              <th scope="col">Would introduce</th>
              <th scope="col">Evaluated</th>
              <th scope="col"><span class="sr-only">Action</span></th>
            </tr>
          </thead>
          <tbody>
            @for (e of rows(); track e.id) {
              <tr [class.open]="e.id === openId()">
                <td class="tag">{{ e.candidateTag }}</td>
                @switch (e.status) {
                  @case ('succeeded') {
                    @if (e.wouldFix && e.wouldIntroduce) {
                      <td><app-severity-counts [counts]="e.wouldFix.counts" /></td>
                      <td><app-severity-counts [counts]="e.wouldIntroduce.counts" /></td>
                    } @else {
                      <td colspan="2" class="lost">Results no longer available</td>
                    }
                  }
                  @case ('failed') {
                    <td colspan="2"><app-status-chip tone="bad" label="Failed" /></td>
                  }
                  @default {
                    <td colspan="2">
                      <app-status-chip
                        tone="run"
                        [label]="e.status === 'queued' ? 'Queued' : 'Running'"
                      />
                    </td>
                  }
                }
                <td class="when">{{ when(e) }}</td>
                <td class="act">
                  <button
                    matButton
                    type="button"
                    class="stitched sm"
                    [attr.aria-label]="'View evaluation of ' + e.candidateTag"
                    (click)="view.emit(e.id)"
                  >
                    View
                  </button>
                </td>
              </tr>
            }
          </tbody>
        </table>
      </div>
    }
  `,
  styles: `
    .lost {
      color: var(--muted);
    }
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
    code {
      font-family: var(--font-mono);
      font-size: 12px;
      padding: 1px 5px;
      border-radius: 5px;
      background: var(--code);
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
    }
    .card {
      padding: 4px 14px;
      overflow-x: auto;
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
      font-size: 13.5px;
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
    tr.open td {
      background: var(--code);
    }
    .tag {
      font-family: var(--font-mono);
      font-size: 13px;
      font-weight: 700;
    }
    app-severity-counts {
      --sev-min-width: 30px;
    }
    .when {
      color: var(--muted);
      font-size: 12.5px;
    }
    .act {
      text-align: right;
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
export class EvaluatedTags {
  readonly evaluations = input.required<Evaluation[]>();
  readonly currentTag = input.required<string>();
  readonly openId = input<string | null>(null);
  readonly now = input.required<Date>();
  readonly view = output<string>();

  readonly query = signal('');
  readonly rows = computed(() =>
    this.evaluations().filter((e) => matchesQuery(this.query(), e.candidateTag)),
  );

  protected readonly whenOf = computed(() => {
    const now = this.now();
    return (e: Evaluation) => (e.finishedAt ? relativeTime(e.finishedAt, now) : '—');
  });

  when(e: Evaluation): string {
    return this.whenOf()(e);
  }
}
