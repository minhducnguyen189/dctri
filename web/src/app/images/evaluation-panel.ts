import { DatePipe, TitleCasePipe } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  inject,
  input,
  linkedSignal,
  output,
  viewChild,
} from '@angular/core';
import { MatButton } from '@angular/material/button';
import { RouterLink } from '@angular/router';
import { Observable, map, of, tap } from 'rxjs';

import { EvaluationService } from '../core/evaluations/evaluation.service';
import { Evaluation } from '../core/evaluations/evaluations.model';
import { CompareGroupKey, bumped } from '../core/scans/scans.model';
import { evaluationReport } from '../export/evaluation-report';
import { ExportMenu } from '../export/export-menu';
import { Report } from '../export/report';
import { CompareGroupTabs } from '../scans/compare-group-tabs';
import {
  CompareCounts,
  CompareHeadline,
  CompareSummary,
  compareVerdict,
} from '../scans/compare-summary';
import { safeUrl } from '../scans/safe-url';
import { relativeTime } from '../scans/scan-time';
import { Banner } from '../shared/banner/banner';
import {
  dbLine,
  failureText,
  liveStatus,
  resultsLost,
  pullPercent,
  pulledLine,
  stepLine,
  stepViews,
} from './evaluate-messages';

/**
 * The open evaluation on the Upgrade tab (story 017): the stepper and pull
 * progress while it runs; once it succeeded, the verdict, the counts before and
 * after, and the pressed group's first rows; or the failure.
 */
@Component({
  selector: 'app-evaluation-panel',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    DatePipe,
    TitleCasePipe,
    MatButton,
    RouterLink,
    Banner,
    CompareHeadline,
    CompareSummary,
    CompareGroupTabs,
    ExportMenu,
  ],
  templateUrl: './evaluation-panel.html',
  styleUrl: './evaluation-panel.scss',
  host: { role: 'region', '[attr.aria-labelledby]': '"ev-heading"' },
})
export class EvaluationPanel {
  readonly evaluation = input.required<Evaluation>();
  readonly now = input.required<Date>();
  /** The last poll failed; the panel keeps the last state. */
  readonly stale = input(false);

  readonly reevaluate = output<string>();
  readonly closed = output<void>();
  readonly retry = output<string>();

  private readonly evaluations = inject(EvaluationService);

  private readonly heading = viewChild<ElementRef<HTMLElement>>('heading');

  /** Fixed is pressed first, and again whenever another evaluation opens. */
  readonly pressed = linkedSignal<string, CompareGroupKey>({
    source: () => this.evaluation().id,
    computation: () => 'fixed',
  });

  readonly steps = computed(() => stepViews(this.evaluation(), this.now()));
  readonly line = computed(() => stepLine(this.evaluation()));
  readonly percent = computed(() => pullPercent(this.evaluation()));
  readonly lost = computed(() => resultsLost(this.evaluation()));
  readonly live = computed(() => liveStatus(this.evaluation()));
  readonly failure = computed(() => failureText(this.evaluation()));
  readonly pulled = computed(() => pulledLine(this.evaluation()));
  readonly db = computed(() => dbLine(this.evaluation()));
  readonly evaluatedAgo = computed(() => {
    const f = this.evaluation().finishedAt;
    return f ? relativeTime(f, this.now()) : '';
  });
  /** The pressed group, its rows and its size. */
  readonly shown = computed(() => {
    const e = this.evaluation();
    const g = { fixed: e.wouldFix, new: e.wouldIntroduce, still: e.stillPresent }[this.pressed()];
    return (
      g ?? { total: 0, rows: [], counts: { critical: 0, high: 0, medium: 0, low: 0, unknown: 0 } }
    );
  });
  /** The three groups' counts; null when a compared scan was deleted. */
  readonly counts = computed<CompareCounts | null>(() => {
    const { wouldFix, wouldIntroduce, stillPresent } = this.evaluation();
    return wouldFix && wouldIntroduce && stillPresent
      ? { fixed: wouldFix.counts, new: wouldIntroduce.counts, still: stillPresent.counts }
      : null;
  });
  readonly totals = computed(() => {
    const e = this.evaluation();
    return {
      fixed: e.wouldFix?.total ?? 0,
      new: e.wouldIntroduce?.total ?? 0,
      still: e.stillPresent?.total ?? 0,
    };
  });
  readonly verdict = computed(() => {
    const c = this.counts();
    const e = this.evaluation();
    return c && compareVerdict(c, e.currentTag, e.candidateTag);
  });
  /** What an export contains, for its menu. */
  readonly exportNote = computed(() => {
    const { fixed, new: added, still } = this.totals();
    const all = fixed + added + still;
    return `${all === 1 ? '1 CVE' : `All ${all} CVEs`}: ${fixed} fixed, ${added} added, ${still} in both`;
  });
  /** The report of the last exported evaluation; a finished one never changes. */
  private exported?: { id: string; report: Report };
  /** Exports have every row; the panel itself is only sent the first few. */
  protected readonly exportReport = (): Observable<Report | null> => {
    const id = this.evaluation().id;
    if (this.exported?.id === id) return of(this.exported.report);
    return this.evaluations.getAll(id).pipe(
      map((r) => (r.kind === 'ok' ? evaluationReport(r.evaluation) : null)),
      tap((report) => {
        if (report) this.exported = { id, report };
      }),
    );
  };
  readonly labels = computed(() => {
    const to = this.evaluation().candidateTag;
    return { fixed: `Fixed in ${to}`, new: `Added by ${to}`, still: 'In both' };
  });
  /** The package column names the image its versions are from. */
  readonly packageHeading = computed(() => {
    const e = this.evaluation();
    return {
      fixed: `Package in ${e.currentTag}`,
      new: `Package in ${e.candidateTag}`,
      still: 'Package',
    }[this.pressed()];
  });
  readonly emptyText = computed(() => {
    const { currentTag: from, candidateTag: to } = this.evaluation();
    return {
      fixed: `${to} doesn’t fix any CVE in ${from}.`,
      new: `${to} doesn’t add any CVE.`,
      still: `No CVE is in both ${from} and ${to}.`,
    }[this.pressed()];
  });
  /** The full comparison, opened on the group listed here. */
  readonly compareLink = computed(() => {
    const e = this.evaluation();
    return e.currentScanId && e.candidateScanId && e.currentScanId !== e.candidateScanId
      ? { a: e.currentScanId, b: e.candidateScanId, group: this.pressed() }
      : null;
  });

  protected readonly safeUrl = safeUrl;
  protected readonly bumped = bumped;

  /** Moves focus to the heading after Evaluate or View. */
  focus(): void {
    const el = this.heading()?.nativeElement;
    if (!el) return;
    el.focus();
    const reduce = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
    el.scrollIntoView?.({ block: 'nearest', behavior: reduce ? 'auto' : 'smooth' });
  }

  versions(v: string[]): string {
    return v.join(', ');
  }
}
