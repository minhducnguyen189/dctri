import { formatDate } from '@angular/common';
import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  LOCALE_ID,
  computed,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { MatButton } from '@angular/material/button';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Subscription, finalize } from 'rxjs';

import { imageRouteId } from '../core/images/images.model';
import { pollWhile } from '../core/scans/poll';
import { tagOf } from '../core/scans/repository';
import { ScanJob, isActive } from '../core/scans/scans.model';
import { ScansService } from '../core/scans/scans.service';
import { Banner } from '../shared/banner/banner';
import { SeverityCounts } from '../shared/severity-counts/severity-counts';
import { StatusChip } from '../shared/status-chip/status-chip';
import { matchesQuery } from '../shared/table-search/matches-query';
import { TableSearch } from '../shared/table-search/table-search';
import { STATUS_TONES } from './status-tone';
import { triggeredByLabel } from './triggered-by';

export type ScanHistoryState =
  | { kind: 'loading' }
  | { kind: 'ok'; repository: string; scans: ScanJob[] }
  | { kind: 'invalid' }
  | { kind: 'error'; reason: 'server' | 'unreachable' };

export const NEED_TWO_SCANS = 'Need at least two scans';
export const SELECT_TWO = 'Select two scans to compare';
export const TWO_SELECTED_TITLE = 'Two scans selected. Clear one to pick another.';

/**
 * Scan history (/scans/history?repo=nginx, story 014): every scan of one
 * image repository across all its tags, newest first. Each row opens the scan
 * result. Reads only the database, so it lists scans of images deleted from
 * the host and works with the runtime down. Ticking two succeeded scans
 * turns Compare into a link to /scans/compare (story 015).
 */
@Component({
  selector: 'app-scan-history-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButton, RouterLink, Banner, SeverityCounts, StatusChip, TableSearch],
  templateUrl: './scan-history-page.html',
  styleUrl: './scan-history-page.scss',
})
export class ScanHistoryPage implements AfterViewInit {
  private readonly scansApi = inject(ScansService);
  private readonly router = inject(Router);
  private readonly locale = inject(LOCALE_ID);
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');
  private request?: Subscription;
  private refreshing = false;

  readonly repo = signal('');
  readonly state = signal<ScanHistoryState>({ kind: 'loading' });

  readonly scans = computed(() => {
    const s = this.state();
    return s.kind === 'ok' ? s.scans : [];
  });
  readonly query = signal('');
  readonly rows = computed(() =>
    this.scans().filter((j) =>
      matchesQuery(this.query(), this.tag(j), this.shortId(j), triggeredByLabel(j), j.status),
    ),
  );
  readonly anyActive = computed(() => this.scans().some((j) => isActive(j)));
  readonly succeededCount = computed(
    () => this.scans().filter((j) => j.status === 'succeeded').length,
  );
  /** Up to two succeeded scan ids to compare, in click order (story 015). */
  readonly selected = signal<readonly string[]>([]);
  /** Checkboxes show only when there are two succeeded scans to pick from. */
  readonly canSelect = computed(() => this.succeededCount() >= 2);
  /** Compare's query once two scans are selected; undefined until then. */
  readonly compareQuery = computed(() => {
    const [a, b] = this.selected();
    return a && b ? { a, b } : undefined;
  });
  /** The hint beside Compare, also its title while it is disabled. */
  readonly compareHint = computed(() => {
    if (!this.canSelect()) return NEED_TWO_SCANS;
    const n = this.selected().length;
    return n === 0 ? SELECT_TWO : `${n} of 2 selected`;
  });

  protected readonly twoSelectedTitle = TWO_SELECTED_TITLE;
  protected readonly tone = (j: ScanJob) => STATUS_TONES[j.status];
  protected readonly triggeredBy = triggeredByLabel;
  protected readonly tag = (j: ScanJob) => tagOf(j.imageRef);
  protected readonly shortId = (j: ScanJob) => imageRouteId(j.imageId).slice(0, 12);

  constructor() {
    inject(ActivatedRoute)
      .queryParamMap.pipe(takeUntilDestroyed())
      .subscribe((p) => {
        this.repo.set(p.get('repo') ?? '');
        this.query.set('');
        this.state.set({ kind: 'loading' });
        this.load();
      });
    pollWhile(this.anyActive, () => this.load());
    inject(DestroyRef).onDestroy(() => this.request?.unsubscribe());
  }

  ngAfterViewInit(): void {
    this.heading().nativeElement.focus();
  }

  /** Load the history. A poll keeps the rows on screen until its answer arrives. */
  load(): void {
    if (this.refreshing) return;
    this.request?.unsubscribe();
    const repo = this.repo();
    if (!repo) {
      this.state.set({ kind: 'invalid' });
      return;
    }
    const polling = this.state().kind === 'ok';
    if (polling) this.refreshing = true;
    else this.state.set({ kind: 'loading' });
    this.request = this.scansApi
      .history(repo)
      .pipe(finalize(() => (this.refreshing = false)))
      .subscribe((r) => {
        switch (r.kind) {
          case 'ok': {
            this.state.set({ kind: 'ok', repository: r.repository, scans: r.scans });
            // Drop selected scans that are gone or no longer succeeded.
            const ok = new Set(r.scans.filter((j) => j.status === 'succeeded').map((j) => j.id));
            const kept = this.selected().filter((id) => ok.has(id));
            if (kept.length !== this.selected().length) this.selected.set(kept);
            break;
          }
          case 'invalid':
            this.state.set({ kind: 'invalid' });
            break;
          default:
            // A failed poll keeps the rows on screen; only a first load shows the error.
            if (this.state().kind !== 'ok') this.state.set({ kind: 'error', reason: r.reason });
        }
      });
  }

  retry(): void {
    this.state.set({ kind: 'loading' });
    this.load();
  }

  /** The scan time: when it finished, or when it was queued while it hasn't. */
  scanTime(j: ScanJob): string {
    return j.finishedAt ?? j.queuedAt;
  }

  /** "2026-12-07 10:15", local time. */
  dateTime(iso: string): string {
    return formatDate(iso, 'yyyy-MM-dd HH:mm', this.locale);
  }

  /** "2026-12-07 10:15:02", local time: the date link's hover title. */
  fullDateTime(iso: string): string {
    return formatDate(iso, 'yyyy-MM-dd HH:mm:ss', this.locale);
  }

  isSelected(j: ScanJob): boolean {
    return this.selected().includes(j.id);
  }

  /** A succeeded scan can be ticked while fewer than two are; a ticked one can be cleared. */
  isPickable(j: ScanJob): boolean {
    return j.status === 'succeeded' && (this.isSelected(j) || this.selected().length < 2);
  }

  toggle(j: ScanJob): void {
    if (this.isSelected(j)) this.selected.update((ids) => ids.filter((id) => id !== j.id));
    else if (this.isPickable(j)) this.selected.update((ids) => [...ids, j.id]);
  }

  /** "Select the scan of 2026-12-08 10:20, tag 1.27.3" */
  pickLabel(j: ScanJob): string {
    const tag = this.tag(j);
    return `Select the scan of ${this.dateTime(this.scanTime(j))}${tag ? `, tag ${tag}` : ''}`;
  }

  /**
   * A click anywhere on a row opens its scan, as the date link does. Clicks
   * on a link (the link navigates itself), on the selection checkbox and text
   * selections are left alone.
   */
  openRow(j: ScanJob, ev: MouseEvent): void {
    if ((ev.target as Element | null)?.closest('a, input, label')) return;
    if (globalThis.getSelection?.()?.toString()) return;
    void this.router.navigate(['/scans', j.id]);
  }
}
