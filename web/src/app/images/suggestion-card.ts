import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { MatButton } from '@angular/material/button';

import { Evaluation, isEvaluationActive } from '../core/evaluations/evaluations.model';
import { Banner } from '../shared/banner/banner';
import { SeverityCounts } from '../shared/severity-counts/severity-counts';
import { StatusChip } from '../shared/status-chip/status-chip';
import { matchesQuery } from '../shared/table-search/matches-query';
import { TableSearch } from '../shared/table-search/table-search';
import { failureText, stepLine } from './evaluate-messages';
import { LINE_LABELS, Suggestion, SuggestionRow } from './suggest';

/** What a row draws in place of counts. */
type RowView =
  | { kind: 'counts'; e: Evaluation }
  | { kind: 'active'; e: Evaluation; label: string; line: string }
  | { kind: 'failed'; e: Evaluation; reason: string }
  | { kind: 'lost'; e: Evaluation }
  | { kind: 'none' };

function rowView(r: SuggestionRow): RowView {
  const e = r.evaluation;
  if (!e) return { kind: 'none' };
  if (isEvaluationActive(e)) {
    return {
      kind: 'active',
      e,
      label: e.status === 'queued' ? 'Queued' : 'Running',
      line: stepLine(e),
    };
  }
  if (e.status === 'failed') {
    const reason = failureText(e).reason;
    return { kind: 'failed', e, reason: reason.charAt(0).toUpperCase() + reason.slice(1) };
  }
  return e.wouldFix && e.wouldIntroduce ? { kind: 'counts', e } : { kind: 'lost', e };
}

/**
 * The Upgrade tab's "Suggested upgrade" card (story 018): the candidates
 * Suggest evaluated, their progress, and the Recommended tag with its reason.
 * Presentational; the tab owns the evaluations.
 */
@Component({
  selector: 'app-suggestion-card',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButton, Banner, SeverityCounts, StatusChip, TableSearch],
  host: { role: 'region', '[attr.aria-labelledby]': '"suggest-heading"' },
  template: `
    @let s = suggestion();
    <p class="sr-only" role="status" aria-atomic="true">{{ live() }}</p>
    <div class="head">
      <div>
        <h2 id="suggest-heading" #heading tabindex="-1">Suggested upgrade</h2>
        <span class="sub"
          >{{ subtitle() }}, against current <code>{{ currentTag() }}</code></span
        >
      </div>
      <button
        matButton
        type="button"
        class="stitched sm"
        aria-label="Close suggestion"
        (click)="closed.emit()"
      >
        Close
      </button>
    </div>

    @switch (s.kind) {
      @case ('running') {
        <p class="progress">
          <strong>Evaluating {{ s.total }} candidate{{ s.total === 1 ? '' : 's' }}…</strong
          >&ngsp;<span class="muted"
            >{{ s.done }} of {{ s.total }} done. This page can be left; evaluations keep
            running.</span
          >
        </p>
      }
      @case ('recommended') {
        <app-banner tone="ok" class="rec">
          <strong class="rec-title">Recommended: {{ s.tag }}</strong>
          <span class="reason">{{ s.reason }}</span>
        </app-banner>
      }
      @case ('none') {
        <app-banner tone="info" class="note">
          <strong>No newer tag in this line reduces vulnerabilities.</strong>
          Newer major versions aren’t suggested; evaluate one from the list below if you want to
          compare.
        </app-banner>
      }
      @case ('failed') {
        <app-banner tone="err" class="note">
          <strong>Couldn’t evaluate the candidates.</strong>
          Open a candidate to see why, or try again.
        </app-banner>
      }
    }
    @if ((s.kind === 'recommended' || s.kind === 'none') && s.stale) {
      <p class="stale">Results from {{ s.stale }}. Suggest again to re-evaluate.</p>
    }

    <app-table-search
      label="Search candidate or line"
      noun="candidate"
      [(query)]="query"
      [shown]="matches().length"
      [total]="rows().length"
      [plain]="true"
    />
    @if (matches().length) {
      <div class="scroll">
        <table>
          <caption class="sr-only">
            Suggestion candidates
          </caption>
          <thead>
            <tr>
              <th scope="col">Candidate</th>
              <th scope="col">Line</th>
              <th scope="col">Would fix</th>
              <th scope="col">Would introduce</th>
              <th scope="col"><span class="sr-only">Action</span></th>
            </tr>
          </thead>
          <tbody>
            @for (r of matches(); track r.candidate.tag) {
              @let v = rowOf(r);
              @let win = s.kind === 'recommended' && s.tag === r.candidate.tag;
              <tr [class.win]="win">
                <td class="tag">
                  {{ r.candidate.tag }}
                  @if (win) {
                    <app-status-chip tone="ok" label="Recommended" />
                  }
                </td>
                <td class="line">{{ lineLabels[r.candidate.line] }}</td>
                @if (v.kind === 'counts') {
                  <td><app-severity-counts [counts]="v.e.wouldFix!.counts" /></td>
                  <td><app-severity-counts [counts]="v.e.wouldIntroduce!.counts" /></td>
                } @else if (v.kind === 'active') {
                  <td colspan="2" class="state">
                    <app-status-chip tone="run" [label]="v.label" />
                    <span class="muted">{{ v.line }}</span>
                  </td>
                } @else if (v.kind === 'failed') {
                  <td colspan="2" class="state">
                    <app-status-chip tone="bad" label="Failed" />
                    <span class="muted">{{ v.reason }}</span>
                  </td>
                } @else if (v.kind === 'lost') {
                  <td colspan="2" class="state muted">Results no longer available</td>
                } @else {
                  <td colspan="2" class="state muted">Not evaluated</td>
                }
                <td class="act">
                  @if (v.kind === 'failed') {
                    <button
                      matButton
                      type="button"
                      class="stitched sm"
                      [attr.aria-label]="'Evaluate ' + r.candidate.tag + ' again'"
                      (click)="evaluate.emit(r.candidate.tag)"
                    >
                      Try again
                    </button>
                  } @else if (v.kind === 'lost' || v.kind === 'none') {
                    <button
                      matButton
                      type="button"
                      class="stitched sm"
                      [attr.aria-label]="'Evaluate ' + r.candidate.tag"
                      (click)="evaluate.emit(r.candidate.tag)"
                    >
                      Evaluate
                    </button>
                  } @else {
                    <button
                      matButton
                      type="button"
                      class="stitched sm"
                      [attr.aria-label]="'View evaluation of ' + r.candidate.tag"
                      (click)="view.emit(v.e.id)"
                    >
                      View
                    </button>
                  }
                </td>
              </tr>
            }
          </tbody>
        </table>
      </div>
    }
  `,
  styleUrl: './suggestion-card.scss',
})
export class SuggestionCard {
  readonly rows = input.required<SuggestionRow[]>();
  readonly suggestion = input.required<Suggestion>();
  readonly currentTag = input.required<string>();
  readonly view = output<string>();
  readonly evaluate = output<string>();
  readonly closed = output<void>();

  readonly query = signal('');
  readonly matches = computed(() =>
    this.rows().filter((r) =>
      matchesQuery(this.query(), r.candidate.tag, LINE_LABELS[r.candidate.line]),
    ),
  );

  private readonly heading = viewChild<ElementRef<HTMLElement>>('heading');
  protected readonly lineLabels = LINE_LABELS;

  protected readonly subtitle = computed(() => {
    const lines = this.rows().map((r) => r.candidate.line);
    if (lines.length > 1) return 'newest same-minor and same-major tags';
    return lines[0] === 'same-minor' ? 'newest same-minor tag' : 'newest same-major tag';
  });

  /** One atomic announcement per outcome; progress bytes aren't announced. */
  protected readonly live = computed(() => {
    const s = this.suggestion();
    switch (s.kind) {
      case 'running':
        return `Evaluating ${s.total} candidate${s.total === 1 ? '' : 's'}`;
      case 'recommended':
        return `Recommended: ${s.tag}`;
      case 'none':
        return 'No newer tag in this line reduces vulnerabilities';
      case 'failed':
        return 'Couldn’t evaluate the candidates';
    }
  });

  protected rowOf(r: SuggestionRow): RowView {
    return rowView(r);
  }

  /** Moves focus to the heading after Suggest. */
  focus(): void {
    const el = this.heading()?.nativeElement;
    if (!el) return;
    el.focus();
    const reduce = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
    el.scrollIntoView?.({ block: 'nearest', behavior: reduce ? 'auto' : 'smooth' });
  }
}
