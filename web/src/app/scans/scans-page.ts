import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MatDialog } from '@angular/material/dialog';
import { Router, RouterLink } from '@angular/router';
import { Subscription, finalize } from 'rxjs';

import { imageRouteId } from '../core/images/images.model';
import { pollWhile } from '../core/scans/poll';
import { repositoryOf } from '../core/scans/repository';
import { ScanJob, isActive } from '../core/scans/scans.model';
import { ScansService } from '../core/scans/scans.service';
import { Banner } from '../shared/banner/banner';
import { BulkDeleteResult } from '../shared/bulk-delete/bulk-delete-frame';
import { ScanError } from '../shared/scan-error/scan-error';
import { Selection, headerState, toggle, toggleAllVisible } from '../shared/selection/selection';
import { SelectionBar } from '../shared/selection/selection-bar';
import { StatusChip } from '../shared/status-chip/status-chip';
import { matchesQuery } from '../shared/table-search/matches-query';
import { TableSearch } from '../shared/table-search/table-search';
import {
  DeleteScanDialog,
  DeleteScanDialogData,
  DeleteScanDialogResult,
} from './delete-scan-dialog';
import { DeleteScansDialog, DeleteScansDialogData } from './delete-scans-dialog';
import { durationLabel, queuedLabel } from './scan-time';
import { STATUS_TONES } from './status-tone';
import { triggeredByLabel } from './triggered-by';

export type ScansState =
  | { kind: 'loading' }
  | { kind: 'ok'; jobs: ScanJob[] }
  | { kind: 'error'; reason: 'server' | 'unreachable' };

/** The banner above the table after a delete. */
export interface ScansNotice {
  kind: 'deleted' | 'gone' | 'running';
  label: string;
}

/**
 * Scan queue (story 011 AC 5, AC 6): every queued and running job, then the
 * last 50 finished, with who triggered each. Polls every 2 s while a job is
 * active. Reads only the database, so it works with the runtime down.
 */
@Component({
  selector: 'app-scans-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButton, RouterLink, Banner, ScanError, SelectionBar, StatusChip, TableSearch],
  templateUrl: './scans-page.html',
  styleUrl: './scans-page.scss',
})
export class ScansPage implements AfterViewInit {
  private readonly scans = inject(ScansService);
  private readonly router = inject(Router);
  private readonly dialog = inject(MatDialog);
  private readonly injector = inject(Injector);
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');
  private request?: Subscription;

  readonly state = signal<ScansState>({ kind: 'loading' });
  readonly refreshing = signal(false);
  /** Ticks with each load, so running durations count up. */
  readonly now = signal(new Date());
  readonly notice = signal<ScansNotice | null>(null);
  /** Job ids whose error row is open. */
  readonly expanded = signal<ReadonlySet<string>>(new Set());

  readonly jobs = computed(() => {
    const s = this.state();
    return s.kind === 'ok' ? s.jobs : [];
  });
  readonly query = signal('');
  readonly rows = computed(() =>
    this.jobs().filter((j) =>
      matchesQuery(this.query(), this.imageLabel(j), j.status, triggeredByLabel(j)),
    ),
  );
  readonly selection = signal<Selection>(new Set());
  /** The ticked scans still listed. One that starts running drops out: it can't be deleted. */
  readonly selected = computed(() =>
    this.jobs().filter((j) => isDeletable(j) && this.selection().has(j.id)),
  );
  protected readonly deletableRows = computed(() => this.rows().filter(isDeletable));
  readonly header = computed(() => headerState(this.selection(), this.deletableRows()));
  readonly anyActive = computed(() => this.jobs().some((j) => isActive(j)));

  protected readonly isDeletable = isDeletable;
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

  /** Confirms, then deletes a queued or finished scan. */
  openDelete(trigger: HTMLElement, j: ScanJob): void {
    this.notice.set(null);
    const label = this.imageLabel(j);
    this.dialog
      .open<DeleteScanDialog, DeleteScanDialogData, DeleteScanDialogResult>(DeleteScanDialog, {
        data: { scan: j, label },
        role: 'alertdialog',
        autoFocus: 'first-tabbable',
        restoreFocus: false, // the button may be gone by then
        ariaLabelledBy: 'delete-scan-title',
        width: '460px',
        maxWidth: 'calc(100vw - 32px)',
      })
      .afterClosed()
      .subscribe((result) => {
        if (result) {
          this.notice.set({ kind: result, label });
          this.request?.unsubscribe(); // its answer may predate the delete
          if (result !== 'running') this.drop(j.id);
          this.load();
        }
        afterNextRender(
          () => (trigger.isConnected ? trigger : this.heading().nativeElement).focus(),
          { injector: this.injector },
        );
      });
  }

  toggleRow(j: ScanJob): void {
    this.selection.update((s) => toggle(s, j.id));
  }

  toggleAll(): void {
    this.selection.update((s) => toggleAllVisible(s, this.deletableRows()));
  }

  /** Clears the ticks. The bar's buttons go with them, so focus moves to the heading. */
  clearSelection(): void {
    this.selection.set(new Set());
    this.heading().nativeElement.focus();
  }

  /** Confirms, then deletes every ticked scan, including any the search hides. */
  openDeleteSelected(trigger: HTMLElement): void {
    const scans = this.selected().map((scan) => ({
      scan,
      label: this.imageLabel(scan),
      queued: this.queued(scan),
    }));
    if (scans.length === 0) return;
    this.notice.set(null);
    this.dialog
      .open<DeleteScansDialog, DeleteScansDialogData, BulkDeleteResult>(DeleteScansDialog, {
        data: { scans },
        role: 'alertdialog',
        autoFocus: 'first-tabbable',
        restoreFocus: false, // the bar may be gone by then
        ariaLabelledBy: 'delete-scans-title',
        width: '560px',
        maxWidth: 'calc(100vw - 32px)',
      })
      .afterClosed()
      .subscribe((result) => {
        if (result) {
          this.request?.unsubscribe(); // its answer may predate the deletes
          this.load();
        }
        // A poll may have taken the bar away while the dialog was open.
        (result || !trigger.isConnected ? this.heading().nativeElement : trigger).focus();
      });
  }

  private drop(id: string): void {
    this.state.update((s) =>
      s.kind === 'ok' ? { kind: 'ok', jobs: s.jobs.filter((x) => x.id !== id) } : s,
    );
  }

  /** A click on a running row opens its page, which shows the live log. */
  openRow(j: ScanJob, ev: MouseEvent): void {
    if (j.status !== 'running') return;
    if ((ev.target as Element | null)?.closest('a, button, input')) return;
    if (globalThis.getSelection?.()?.toString()) return;
    void this.router.navigate(['/scans', j.id]);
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

/** Queued and finished scans can be deleted; a running one can't. */
function isDeletable(j: ScanJob): boolean {
  return j.status !== 'running';
}
