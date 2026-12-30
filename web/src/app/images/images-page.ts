import { DOCUMENT, DatePipe } from '@angular/common';
import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  Injector,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { MatButton } from '@angular/material/button';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Subscription } from 'rxjs';

import { imageRouteId } from '../core/images/images.model';
import { ImagesService } from '../core/images/images.service';
import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
import { ScanStatusService } from '../core/scans/scan-status.service';
import { EnqueueResult, ScanJob, isActive } from '../core/scans/scans.model';
import { Banner, BannerTone } from '../shared/banner/banner';
import { ScanError } from '../shared/scan-error/scan-error';
import type { BulkDeleteResult } from '../shared/bulk-delete/bulk-delete-frame';
import { Selection, headerState, toggle, toggleAllVisible } from '../shared/selection/selection';
import { SelectionBar } from '../shared/selection/selection-bar';
import { countsText } from '../shared/severity-counts/severity-counts';
import { SearchBox } from '../shared/table-search/search-box';
import { HostTotals } from './host-totals';
import {
  ImageRow,
  SortKey,
  filterRows,
  formatSize,
  hostTotals,
  parseSort,
  sortRows,
  toRows,
} from './image-rows';
import { selectedIds, taggedIds } from './image-selection';
import type { DeleteSelectedDialogData } from './delete-selected-dialog';
import type { DeleteUnusedDialogData } from './delete-unused-dialog';
import type { PruneImagesDialogData, PruneImagesDialogResult } from './prune-images-dialog';
import type { ScanAllDialogData, ScanAllDialogResult } from './scan-all-dialog';
import { ScanCell } from './scan-cell';
import { prunableImages, unusedImages, usedImages } from './unused-images';

export type ImagesState =
  | { kind: 'loading' }
  | { kind: 'ok'; rows: ImageRow[] }
  | { kind: 'runtime-down' }
  | { kind: 'error'; reason: 'server' | 'unreachable' };

/** The banner after a scan request. err uses role="alert"; the rest sit in the status region. */
export type ScanFeedback =
  | { tone: Exclude<BannerTone, 'err'>; text: string }
  | { tone: 'err'; reason: 'server' | 'unreachable' };

/** ok and info feedback clears itself after this long. */
export const FEEDBACK_MS = 6_000;

/** "scanned 2 h ago" refreshes this often while the tab is visible (story 013). */
export const NOW_TICK_MS = 60_000;

/** What the content area shows once the list has loaded. */
export type ImagesView = 'empty' | 'only-untagged' | 'no-match' | 'table';

/**
 * Every image on the host (story 008): one row per repository:tag, untagged
 * images behind "Show untagged", and a search that filters as you type.
 * Everything after the one GET /api/images happens in the browser.
 *
 * Story 011 adds scanning: row checkboxes (selection is per image id), a Scan
 * button per row, a bar to scan or delete the ticked images, Scan all, and the
 * Latest scan column, kept current by ScanStatusService.
 *
 * Story 013 keeps each image's last succeeded counts in that column with
 * "scanned 2 h ago", sorts by severity from its header (?sort=severity), and
 * shows host totals above the toolbar.
 */
@Component({
  selector: 'app-images-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    DatePipe,
    MatButton,
    RouterLink,
    Banner,
    HostTotals,
    ScanCell,
    ScanError,
    SearchBox,
    SelectionBar,
  ],
  templateUrl: './images-page.html',
  styleUrl: './images-page.scss',
})
export class ImagesPage implements AfterViewInit {
  private readonly images = inject(ImagesService);
  private readonly runtime = inject(RuntimeStatusService);
  private readonly scanStatus = inject(ScanStatusService);
  private readonly injector = inject(Injector);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');
  private readonly search = viewChild(SearchBox);
  private request?: Subscription;

  readonly state = signal<ImagesState>({ kind: 'loading' });
  /** A reload is in flight while the old rows stay on screen. */
  readonly refreshing = signal(false);
  readonly query = signal('');
  readonly showUntagged = signal(false);

  readonly loading = computed(() => this.state().kind === 'loading');
  readonly rows = computed(() => {
    const s = this.state();
    return s.kind === 'ok' ? s.rows : [];
  });
  /** Name order (default) or severity order, from ?sort=severity. */
  readonly sort = signal<SortKey>(parseSort(this.route.snapshot.queryParamMap.get('sort')));
  /** Each image's newest succeeded job: the counts the row and the totals use. */
  readonly succeeded = this.scanStatus.succeeded;
  readonly visibleRows = computed(() =>
    sortRows(
      filterRows(this.rows(), this.query(), this.showUntagged()),
      this.succeeded(),
      this.sort(),
    ),
  );
  /** Host totals over every image, whatever the filter hides; null while loading. */
  readonly totals = computed(() =>
    this.state().kind === 'ok' ? hostTotals(this.rows(), this.succeeded()) : null,
  );
  /** The clock for "scanned 2 h ago". */
  readonly now = signal(new Date());
  readonly untaggedCount = computed(() => this.rows().filter((r) => r.untagged).length);
  readonly taggedCount = computed(() => this.rows().length - this.untaggedCount());
  readonly searching = computed(() => this.query().trim() !== '');

  readonly view = computed<ImagesView>(() => {
    if (this.rows().length === 0) return 'empty';
    if (this.taggedCount() === 0 && !this.showUntagged() && !this.searching())
      return 'only-untagged';
    return this.visibleRows().length === 0 ? 'no-match' : 'table';
  });

  /** "4 images · 1 untagged hidden", or "1 of 4 images" while searching. */
  readonly countText = computed(() => {
    const shown = this.showUntagged() ? this.rows().length : this.taggedCount();
    if (this.searching()) return `${this.visibleRows().length} of ${plural(shown, 'image')}`;
    const hidden = this.showUntagged() ? 0 : this.untaggedCount();
    return hidden > 0
      ? `${plural(shown, 'image')} · ${hidden} untagged hidden`
      : plural(shown, 'image');
  });

  /** Each image's newest scan job. */
  readonly scans = this.scanStatus.latest;
  readonly selection = signal<Selection>(new Set());
  /** Row keys whose error row is open. */
  readonly expanded = signal<ReadonlySet<string>>(new Set());
  /** A POST /api/scans from this page is in flight. */
  readonly queuing = signal(false);
  readonly feedback = signal<ScanFeedback | null>(null);
  /** The latest scan transition, for screen readers. */
  readonly announcement = signal('');
  private feedbackTimer?: ReturnType<typeof setTimeout>;

  readonly selected = computed(() => selectedIds(this.selection(), this.rows()));
  readonly header = computed(() => headerState(this.selection(), this.visibleRows()));
  readonly tagged = computed(() => taggedIds(this.rows()));
  /** Images no container uses, for Delete unused. */
  readonly unused = computed(() => unusedImages(this.rows()));
  private readonly engine = computed(() => {
    const s = this.runtime.state();
    return s.kind === 'up' ? s.info.runtime : 'docker';
  });
  /** Those the engine's own prune deletes. */
  readonly prunable = computed(() => prunableImages(this.unused(), this.engine()));

  protected readonly formatSize = formatSize;
  protected readonly isActive = isActive;
  protected readonly imageRouteId = imageRouteId;

  constructor() {
    this.load();
    // Story 007 polls while the runtime is down; when it's back, reload.
    effect(() => {
      const up = this.runtime.state().kind === 'up';
      if (up && untracked(this.state).kind === 'runtime-down') untracked(() => this.load());
    });
    this.scanStatus.load();
    this.announceTransitions();
    const stopClock = this.startClock();
    inject(DestroyRef).onDestroy(() => {
      this.request?.unsubscribe();
      clearTimeout(this.feedbackTimer);
      stopClock();
    });
  }

  /** Move focus to the page heading after navigation, as the other pages do. */
  ngAfterViewInit(): void {
    this.heading().nativeElement.focus();
  }

  /** Load the list. With rows on screen (Refresh), keep them until the answer arrives. */
  load(): void {
    this.request?.unsubscribe();
    if (this.state().kind === 'ok') this.refreshing.set(true);
    else this.state.set({ kind: 'loading' });
    this.request = this.images.list().subscribe((r) => {
      this.refreshing.set(false);
      switch (r.kind) {
        case 'ok':
          this.state.set({ kind: 'ok', rows: toRows(r.images) });
          break;
        case 'runtime-down':
          this.state.set({ kind: 'runtime-down' });
          break;
        default:
          this.state.set({ kind: 'error', reason: r.reason });
      }
    });
  }

  refresh(): void {
    if (this.refreshing() || this.loading()) return;
    this.load();
    this.scanStatus.load();
  }

  scanJob(row: ImageRow): ScanJob | undefined {
    return this.scans().get(row.id);
  }

  summary(row: ImageRow): ScanJob | undefined {
    return this.succeeded().get(row.id);
  }

  /** The Latest scan header: name order ⇄ severity order, kept in the URL without new history. */
  toggleSort(): void {
    const next: SortKey = this.sort() === 'severity' ? 'name' : 'severity';
    this.sort.set(next);
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams: { sort: next === 'severity' ? 'severity' : null },
      queryParamsHandling: 'merge',
      replaceUrl: true,
    });
  }

  toggleRow(row: ImageRow): void {
    this.selection.update((s) => toggle(s, row.id));
  }

  toggleAll(): void {
    this.selection.update((s) => toggleAllVisible(s, this.visibleRows()));
  }

  toggleError(row: ImageRow): void {
    this.expanded.update((s) => {
      const next = new Set(s);
      if (!next.delete(row.key)) next.add(row.key);
      return next;
    });
  }

  /** The row's Scan / Retry button. */
  scanRow(row: ImageRow): void {
    if (isActive(this.scanJob(row))) return;
    this.queue([row.id], false);
  }

  scanSelected(): void {
    const ids = this.selected();
    if (ids.length > 0) this.queue(ids, true);
  }

  /**
   * Scan all asks first. MatDialog and the dialog load on first use, keeping
   * them out of the initial bundle (Images is the start page).
   */
  async openScanAll(): Promise<void> {
    const ids = this.tagged();
    if (ids.length === 0 || this.queuing()) return;
    const [{ MatDialog }, { ScanAllDialog }] = await Promise.all([
      import('@angular/material/dialog'),
      import('./scan-all-dialog'),
    ]);
    this.injector
      .get(MatDialog)
      .open<InstanceType<typeof ScanAllDialog>, ScanAllDialogData, ScanAllDialogResult>(
        ScanAllDialog,
        {
          data: { ids },
          autoFocus: 'first-tabbable',
          restoreFocus: true,
          ariaLabelledBy: 'scan-all-title',
          width: '460px',
          maxWidth: 'calc(100vw - 32px)',
        },
      )
      .afterClosed()
      .subscribe((r) => {
        if (r) this.handleResult(r, false);
      });
  }

  /** Clears the ticks. The bar's buttons go with them, so focus moves to the heading. */
  clearSelection(): void {
    this.selection.set(new Set());
    this.heading().nativeElement.focus();
  }

  /** Delete the ticked images, including any the search hides; those in use are listed and kept. */
  async openDeleteSelected(trigger: HTMLElement): Promise<void> {
    const [{ MatDialog }, { DeleteSelectedDialog }] = await Promise.all([
      import('@angular/material/dialog'),
      import('./delete-selected-dialog'),
    ]);
    const rows = this.rows().filter((r) => this.selection().has(r.id));
    if (rows.length === 0) return;
    this.injector
      .get(MatDialog)
      .open<InstanceType<typeof DeleteSelectedDialog>, DeleteSelectedDialogData, BulkDeleteResult>(
        DeleteSelectedDialog,
        {
          data: { images: unusedImages(rows), inUse: usedImages(rows) },
          role: 'alertdialog',
          autoFocus: 'first-tabbable',
          restoreFocus: false, // the bar may be gone by then
          ariaLabelledBy: 'delete-selected-title',
          width: '560px',
          maxWidth: 'calc(100vw - 32px)',
        },
      )
      .afterClosed()
      .subscribe((r) => {
        if (r) this.load();
        (r ? this.heading().nativeElement : trigger).focus();
      });
  }

  /** Delete unused: pick what to delete, then one image at a time. */
  async openDeleteUnused(): Promise<void> {
    const images = this.unused();
    if (images.length === 0) return;
    const [{ MatDialog }, { DeleteUnusedDialog }] = await Promise.all([
      import('@angular/material/dialog'),
      import('./delete-unused-dialog'),
    ]);
    this.injector
      .get(MatDialog)
      .open<InstanceType<typeof DeleteUnusedDialog>, DeleteUnusedDialogData, BulkDeleteResult>(
        DeleteUnusedDialog,
        {
          data: { images },
          autoFocus: 'first-tabbable',
          restoreFocus: true,
          ariaLabelledBy: 'delete-unused-title',
          width: '560px',
          maxWidth: 'calc(100vw - 32px)',
        },
      )
      .afterClosed()
      .subscribe((r) => {
        if (r) this.load();
      });
  }

  /** Prune: `docker image prune` / `podman image prune` in one step. */
  async openPrune(): Promise<void> {
    const images = this.prunable();
    if (images.length === 0) return;
    const [{ MatDialog }, { PruneImagesDialog }] = await Promise.all([
      import('@angular/material/dialog'),
      import('./prune-images-dialog'),
    ]);
    this.injector
      .get(MatDialog)
      .open<InstanceType<typeof PruneImagesDialog>, PruneImagesDialogData, PruneImagesDialogResult>(
        PruneImagesDialog,
        {
          data: { images, engine: this.engine() },
          autoFocus: 'first-tabbable',
          restoreFocus: true,
          ariaLabelledBy: 'prune-images-title',
          width: '460px',
          maxWidth: 'calc(100vw - 32px)',
        },
      )
      .afterClosed()
      .subscribe((r) => {
        if (!r) return;
        if (r.kind === 'ok') this.setFeedback({ tone: 'ok', text: prunedText(r) });
        this.load();
      });
  }

  private queue(ids: string[], clearSelection: boolean): void {
    if (this.queuing()) return;
    this.queuing.set(true);
    this.setFeedback(null);
    this.scanStatus.scan(ids).subscribe((r) => {
      this.queuing.set(false);
      this.handleResult(r, clearSelection);
    });
  }

  private handleResult(r: EnqueueResult, clearSelection: boolean): void {
    switch (r.kind) {
      case 'ok':
        if (clearSelection) this.clearSelection();
        // Rows that just went back to Queued drop their old error row.
        this.expanded.set(new Set());
        this.setFeedback(
          feedbackFor(
            r.jobs.filter((j) => j.created).length,
            r.jobs.filter((j) => !j.created).length,
            r.missing.length,
          ),
        );
        return;
      case 'runtime-down':
        this.state.set({ kind: 'runtime-down' });
        return;
      default:
        this.setFeedback({ tone: 'err', reason: r.reason });
    }
  }

  private setFeedback(f: ScanFeedback | null): void {
    clearTimeout(this.feedbackTimer);
    this.feedback.set(f);
    if (f && (f.tone === 'ok' || f.tone === 'info')) {
      this.feedbackTimer = setTimeout(() => this.feedback.set(null), FEEDBACK_MS);
    }
  }

  /** Announce queued/running → succeeded/failed, without moving focus. */
  private announceTransitions(): void {
    let prev: ReadonlyMap<string, ScanJob> = new Map();
    effect(() => {
      const next = this.scans();
      for (const [id, j] of next) {
        const before = prev.get(id);
        if (!isActive(before) || isActive(j) || before?.id !== j.id) continue;
        const name = j.imageRef || j.imageId.replace(/^sha256:/, '').slice(0, 12);
        this.announcement.set(
          j.status === 'succeeded' && j.counts
            ? `${name} scan finished: ${countsText(j.counts)}`
            : `${name} scan failed`,
        );
      }
      prev = next;
    });
  }

  /** Tick now every NOW_TICK_MS while the tab is visible, and at once when it is shown again. */
  private startClock(): () => void {
    const doc = inject(DOCUMENT);
    const visible = () => doc.visibilityState !== 'hidden';
    const tick = () => {
      if (visible()) this.now.set(new Date());
    };
    const timer = setInterval(tick, NOW_TICK_MS);
    doc.addEventListener('visibilitychange', tick);
    return () => {
      clearInterval(timer);
      doc.removeEventListener('visibilitychange', tick);
    };
  }

  /** Clear search and put focus back in the box. */
  clearSearch(): void {
    this.search()?.clear();
  }
}

/** "Deleted 12 untagged images. The engine reports 3.4 GB freed." */
export function prunedText(r: { removed: number; reclaimed: number }): string {
  if (r.removed === 0) return 'There were no untagged images to delete.';
  const freed = r.reclaimed > 0 ? ` The engine reports ${formatSize(r.reclaimed)} freed.` : '';
  return `Deleted ${plural(r.removed, 'untagged image')}.${freed}`;
}

/** The banner after a successful POST: what was queued, already queued, or skipped. */
export function feedbackFor(
  created: number,
  existing: number,
  missing: number,
): ScanFeedback | null {
  const parts: string[] = [];
  if (created > 0) parts.push(`Queued ${plural(created, 'scan')}.`);
  if (existing > 0)
    parts.push(`${plural(existing, 'image')} ${existing === 1 ? 'was' : 'were'} already queued.`);
  if (missing > 0)
    parts.push(
      `${plural(missing, 'image')} ${missing === 1 ? 'is' : 'are'} no longer on this host and ${missing === 1 ? 'was' : 'were'} skipped. Select Refresh to update the list.`,
    );
  if (parts.length === 0) return null;
  const tone = missing > 0 ? 'warn' : existing > 0 ? 'info' : 'ok';
  return { tone, text: parts.join(' ') };
}

function plural(n: number, word: string): string {
  return `${n} ${word}${n === 1 ? '' : 's'}`;
}
