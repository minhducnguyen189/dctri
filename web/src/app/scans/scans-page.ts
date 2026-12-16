import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  computed,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { MatButton } from '@angular/material/button';
import { RouterLink } from '@angular/router';
import { Subscription, finalize } from 'rxjs';

import { imageRouteId } from '../core/images/images.model';
import { pollWhile } from '../core/scans/poll';
import { repositoryOf } from '../core/scans/repository';
import { ScanJob, isActive } from '../core/scans/scans.model';
import { ScansService } from '../core/scans/scans.service';
import { Banner } from '../shared/banner/banner';
import { ScanError } from '../shared/scan-error/scan-error';
import { StatusChip } from '../shared/status-chip/status-chip';
import { durationLabel, queuedLabel } from './scan-time';
import { STATUS_TONES } from './status-tone';
import { triggeredByLabel } from './triggered-by';

export type ScansState =
  | { kind: 'loading' }
  | { kind: 'ok'; jobs: ScanJob[] }
  | { kind: 'error'; reason: 'server' | 'unreachable' };

/**
 * Scan queue (story 011 AC 5, AC 6): every queued and running job, then the
 * last 50 finished, with who triggered each. Polls every 2 s while a job is
 * active. Reads only the database, so it works with the runtime down.
 */
@Component({
  selector: 'app-scans-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButton, RouterLink, Banner, ScanError, StatusChip],
  templateUrl: './scans-page.html',
  styleUrl: './scans-page.scss',
})
export class ScansPage implements AfterViewInit {
  private readonly scans = inject(ScansService);
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');
  private request?: Subscription;

  readonly state = signal<ScansState>({ kind: 'loading' });
  readonly refreshing = signal(false);
  /** Ticks with each load, so running durations count up. */
  readonly now = signal(new Date());
  /** Job ids whose error row is open. */
  readonly expanded = signal<ReadonlySet<string>>(new Set());

  readonly jobs = computed(() => {
    const s = this.state();
    return s.kind === 'ok' ? s.jobs : [];
  });
  readonly anyActive = computed(() => this.jobs().some((j) => isActive(j)));

  protected readonly tone = (j: ScanJob) => STATUS_TONES[j.status];
  protected readonly triggeredBy = triggeredByLabel;
  protected readonly queued = (j: ScanJob) => queuedLabel(j.queuedAt, this.now());
  protected readonly duration = (j: ScanJob) => durationLabel(j, this.now());
  protected readonly imageRouteId = imageRouteId;
  protected readonly repositoryOf = repositoryOf;

  constructor() {
    this.load();
    pollWhile(this.anyActive, () => this.load());
    inject(DestroyRef).onDestroy(() => this.request?.unsubscribe());
  }

  ngAfterViewInit(): void {
    this.heading().nativeElement.focus();
  }

  /** Load the queue. With rows on screen (Refresh or a poll), keep them until the answer arrives. */
  load(): void {
    if (this.refreshing()) return;
    this.request?.unsubscribe();
    if (this.state().kind === 'ok') this.refreshing.set(true);
    else this.state.set({ kind: 'loading' });
    this.request = this.scans
      .list()
      .pipe(finalize(() => this.refreshing.set(false)))
      .subscribe((r) => {
        this.now.set(new Date());
        if (r.kind === 'ok') this.state.set({ kind: 'ok', jobs: [...r.active, ...r.recent] });
        // A failed poll keeps the rows on screen; only a first load shows the error.
        else if (this.state().kind !== 'ok') this.state.set({ kind: 'error', reason: r.reason });
      });
  }

  refresh(): void {
    if (this.state().kind !== 'loading') this.load();
  }

  toggleError(j: ScanJob): void {
    this.expanded.update((s) => {
      const next = new Set(s);
      if (!next.delete(j.id)) next.add(j.id);
      return next;
    });
  }

  imageLabel(j: ScanJob): string {
    return j.imageRef || imageRouteId(j.imageId).slice(0, 12);
  }
}
