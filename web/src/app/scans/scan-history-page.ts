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
import { STATUS_TONES } from './status-tone';
import { triggeredByLabel } from './triggered-by';

export type ScanHistoryState =
  | { kind: 'loading' }
  | { kind: 'ok'; repository: string; scans: ScanJob[] }
  | { kind: 'invalid' }
  | { kind: 'error'; reason: 'server' | 'unreachable' };

export const NEED_TWO_SCANS = 'Need at least two scans';
export const COMPARE_SOON = 'Comparing scans is coming soon';

/**
 * Scan history (/scans/history?repo=nginx, story 014): every scan of one
 * image repository across all its tags, newest first. Each row opens the scan
 * result. Reads only the database, so it lists scans of images deleted from
 * the host and works with the runtime down. Compare stays disabled until
 * story 015.
 */
@Component({
  selector: 'app-scan-history-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButton, RouterLink, Banner, SeverityCounts, StatusChip],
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
  readonly anyActive = computed(() => this.scans().some((j) => isActive(j)));
  readonly succeededCount = computed(
    () => this.scans().filter((j) => j.status === 'succeeded').length,
  );
  /** Why Compare is disabled; story 015 makes it work with two or more. */
  readonly compareHint = computed(() =>
    this.succeededCount() < 2 ? NEED_TWO_SCANS : COMPARE_SOON,
  );

  protected readonly tone = (j: ScanJob) => STATUS_TONES[j.status];
  protected readonly triggeredBy = triggeredByLabel;
  protected readonly tag = (j: ScanJob) => tagOf(j.imageRef);
  protected readonly shortId = (j: ScanJob) => imageRouteId(j.imageId).slice(0, 12);

  constructor() {
    inject(ActivatedRoute)
      .queryParamMap.pipe(takeUntilDestroyed())
      .subscribe((p) => {
        this.repo.set(p.get('repo') ?? '');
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
          case 'ok':
            this.state.set({ kind: 'ok', repository: r.repository, scans: r.scans });
            break;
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

  /**
   * A click anywhere on a row opens its scan, as the date link does. Clicks
   * on a link (the link navigates itself) and text selections are left alone.
   */
  openRow(j: ScanJob, ev: MouseEvent): void {
    if ((ev.target as Element | null)?.closest('a')) return;
    if (globalThis.getSelection?.()?.toString()) return;
    void this.router.navigate(['/scans', j.id]);
  }
}
