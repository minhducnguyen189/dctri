import { NgTemplateOutlet } from '@angular/common';
import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MatDialog } from '@angular/material/dialog';
import { Subscription } from 'rxjs';

import { pollWhile } from '../core/scans/poll';
import { Schedule } from '../core/schedules/schedules.model';
import { SchedulesService } from '../core/schedules/schedules.service';
import { Banner } from '../shared/banner/banner';
import { matchesQuery } from '../shared/table-search/matches-query';
import { TableSearch } from '../shared/table-search/table-search';
import {
  DeleteScheduleDialog,
  DeleteScheduleDialogData,
  DeleteScheduleDialogResult,
} from './delete-schedule-dialog';
import { ScheduleDialog, ScheduleDialogData, ScheduleDialogResult } from './schedule-dialog';
import { lastRunLabel, scopeLabel, serverTime, whenLabel } from './schedule-labels';

export type SchedulesState =
  | { kind: 'loading' }
  | { kind: 'content'; timezone: string; schedules: Schedule[] } // [] = empty state
  | { kind: 'error'; reason: 'unreachable' | 'server' };

/** The banner above the table after an action. */
export type Notice =
  | { kind: 'created' | 'saved'; name: string; nextRun: string | null }
  | { kind: 'deleted' | 'gone'; name: string }
  | { kind: 'toggle-failed'; name: string; enable: boolean; reason: 'unreachable' | 'server' };

/**
 * How long after a run is due the page reloads: listing the images can take
 * 10 s, so by then the run is normally recorded.
 */
export const DUE_RELOAD_MS = 15_000;
/** Bounds of that delay, so a browser clock that is off can't cause rapid reloads. */
export const MIN_DUE_RELOAD_MS = 30_000;
export const MAX_DUE_RELOAD_MS = 3_600_000;

/** Admin only: every scan schedule, with create, edit, enable or disable, and delete. */
@Component({
  selector: 'app-schedules-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgTemplateOutlet, MatButton, Banner, TableSearch],
  templateUrl: './schedules-page.html',
  styleUrl: './schedules-page.scss',
})
export class SchedulesPage implements AfterViewInit {
  private readonly service = inject(SchedulesService);
  private readonly dialog = inject(MatDialog);
  private readonly injector = inject(Injector);
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');

  readonly state = signal<SchedulesState>({ kind: 'loading' });
  readonly query = signal('');
  /** The scope matches on every repository, also those behind "and 3 more". */
  readonly rows = computed(() => {
    const s = this.state();
    if (s.kind !== 'content') return [];
    return s.schedules.filter((x) =>
      matchesQuery(this.query(), x.name, whenLabel(x), scopeLabel(x), ...x.repositories),
    );
  });
  readonly notice = signal<Notice | null>(null);
  /** Ids of the rows whose toggle is being saved. */
  readonly toggling = signal<ReadonlySet<string>>(new Set());

  private readonly anyRunning = computed(() => {
    const s = this.state();
    return s.kind === 'content' && s.schedules.some((x) => (x.lastRun?.pending ?? 0) > 0);
  });
  /** The quiet reload in flight. */
  private refreshing?: Subscription;
  private dueTimer?: ReturnType<typeof setTimeout>;

  protected readonly lastRunLabel = lastRunLabel;
  protected readonly whenLabel = whenLabel;
  protected readonly scopeLabel = scopeLabel;
  protected readonly serverTime = serverTime;

  constructor() {
    this.load();
    pollWhile(this.anyRunning, () => this.refresh());
    effect(() => this.reloadWhenDue(this.state()));
    inject(DestroyRef).onDestroy(() => {
      clearTimeout(this.dueTimer);
      this.refreshing?.unsubscribe();
    });
  }

  /** Move focus to the page heading after navigation, as the other pages do. */
  ngAfterViewInit(): void {
    this.heading().nativeElement.focus();
  }

  load(): void {
    this.refreshing?.unsubscribe();
    this.state.set({ kind: 'loading' });
    this.service
      .list()
      .subscribe((r) =>
        this.state.set(
          r.kind === 'ok'
            ? { kind: 'content', timezone: r.timezone, schedules: r.schedules }
            : { kind: 'error', reason: r.reason },
        ),
      );
  }

  /**
   * Reloads without the skeleton. On failure the old rows stay. Skipped while
   * a toggle is saving or the previous reload hasn't answered.
   */
  private refresh(): void {
    if (this.state().kind !== 'content' || this.toggling().size > 0) return;
    if (this.refreshing && !this.refreshing.closed) return;
    this.refreshing = this.service.list().subscribe((r) => {
      if (r.kind === 'ok')
        this.state.set({ kind: 'content', timezone: r.timezone, schedules: r.schedules });
    });
  }

  /** Reloads shortly after the soonest next run, so the page shows it starting. */
  private reloadWhenDue(state: SchedulesState): void {
    clearTimeout(this.dueTimer);
    if (state.kind !== 'content') return;
    const next = Math.min(
      ...state.schedules.flatMap((s) => (s.nextRun ? [Date.parse(s.nextRun)] : [])),
    );
    if (!Number.isFinite(next)) return;
    const delay = next + DUE_RELOAD_MS - Date.now();
    this.dueTimer = setTimeout(
      () => {
        this.refresh();
        this.reloadWhenDue(this.state()); // again, in case this reload fails or is skipped
      },
      Math.min(Math.max(delay, MIN_DUE_RELOAD_MS), MAX_DUE_RELOAD_MS),
    );
  }

  /** Opens the form: to edit s, or to create a schedule without one. */
  openForm(trigger: HTMLElement, s?: Schedule): void {
    this.notice.set(null);
    const state = this.state();
    this.dialog
      .open<ScheduleDialog, ScheduleDialogData, ScheduleDialogResult>(ScheduleDialog, {
        data: { schedule: s, timezone: state.kind === 'content' ? state.timezone : null },
        autoFocus: 'first-tabbable',
        restoreFocus: false, // see focusAfterRender
        ariaLabelledBy: 'schedule-title',
        width: '460px',
        maxWidth: 'calc(100vw - 32px)',
        maxHeight: 'calc(100vh - 32px)', // the tallest form scrolls on a laptop screen
      })
      .afterClosed()
      .subscribe((result) => {
        if (result === 'gone') {
          this.removed('gone', s!);
        } else if (result) {
          const { name, nextRun } = result;
          this.notice.set({ kind: s ? 'saved' : 'created', name, nextRun });
          if (!s) this.query.set(''); // it could hide the new schedule
          this.put(result);
        }
        this.focusAfterRender(trigger);
      });
  }

  openDelete(trigger: HTMLElement, s: Schedule): void {
    this.notice.set(null);
    this.dialog
      .open<DeleteScheduleDialog, DeleteScheduleDialogData, DeleteScheduleDialogResult>(
        DeleteScheduleDialog,
        {
          data: { schedule: s },
          role: 'alertdialog',
          autoFocus: 'first-tabbable',
          restoreFocus: false,
          ariaLabelledBy: 'delete-schedule-title',
          width: '460px',
          maxWidth: 'calc(100vw - 32px)',
        },
      )
      .afterClosed()
      .subscribe((result) => {
        if (result) this.removed(result, s);
        this.focusAfterRender(trigger);
      });
  }

  /** Saves the row with enabled flipped. On failure the toggle goes back. */
  toggle(s: Schedule, input: HTMLInputElement): void {
    this.notice.set(null);
    this.refreshing?.unsubscribe();
    this.toggling.update((ids) => new Set(ids).add(s.id));
    const { id, nextRun: _next, lastRun: _last, ...settings } = s;
    this.service.update(id, { ...settings, enabled: !s.enabled }).subscribe((r) => {
      this.toggling.update((ids) => new Set([...ids].filter((x) => x !== id)));
      switch (r.kind) {
        case 'ok':
          this.put(r.schedule);
          break;
        case 'not-found':
          this.removed('gone', s);
          break;
        default:
          input.checked = s.enabled; // the binding didn't change, so Angular won't reset it
          this.notice.set({
            kind: 'toggle-failed',
            name: s.name,
            enable: !s.enabled,
            reason: r.kind === 'unreachable' ? 'unreachable' : 'server',
          });
      }
      // Disabling the toggle while it saved dropped the focus from it.
      if (document.activeElement === document.body) this.focusAfterRender(input);
    });
  }

  /** Adds or replaces a schedule in the list, sorted as the server sorts it. */
  private put(saved: Schedule): void {
    this.refreshing?.unsubscribe(); // its answer may predate the change
    const state = this.state();
    if (state.kind !== 'content') {
      this.load(); // created while the list was loading or had failed
      return;
    }
    const key = (s: Schedule) => s.name.toLowerCase();
    const schedules = [...state.schedules.filter((s) => s.id !== saved.id), saved].sort((a, b) =>
      key(a) < key(b) ? -1 : 1,
    );
    this.state.set({ ...state, schedules });
  }

  private removed(kind: 'deleted' | 'gone', s: Schedule): void {
    this.refreshing?.unsubscribe(); // its answer may predate the change
    this.notice.set({ kind, name: s.name });
    this.state.update((state) =>
      state.kind === 'content'
        ? { ...state, schedules: state.schedules.filter((x) => x.id !== s.id) }
        : state,
    );
  }

  /** Focuses el once the list has updated, or the heading if el is gone from it. */
  private focusAfterRender(el: HTMLElement): void {
    afterNextRender(() => (el.isConnected ? el : this.heading().nativeElement).focus(), {
      injector: this.injector,
    });
  }
}
