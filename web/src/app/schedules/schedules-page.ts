import { NgTemplateOutlet } from '@angular/common';
import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MatDialog } from '@angular/material/dialog';

import { Schedule } from '../core/schedules/schedules.model';
import { SchedulesService } from '../core/schedules/schedules.service';
import { Banner } from '../shared/banner/banner';
import {
  DeleteScheduleDialog,
  DeleteScheduleDialogData,
  DeleteScheduleDialogResult,
} from './delete-schedule-dialog';
import { ScheduleDialog, ScheduleDialogData, ScheduleDialogResult } from './schedule-dialog';
import { scopeLabel, serverTime, whenLabel } from './schedule-labels';

export type SchedulesState =
  | { kind: 'loading' }
  | { kind: 'content'; timezone: string; schedules: Schedule[] } // [] = empty state
  | { kind: 'error'; reason: 'unreachable' | 'server' };

/** The banner above the table after an action. */
export type Notice =
  | { kind: 'created' | 'saved'; name: string; nextRun: string | null }
  | { kind: 'deleted' | 'gone'; name: string }
  | { kind: 'toggle-failed'; name: string; enable: boolean; reason: 'unreachable' | 'server' };

/** Admin only: every scan schedule, with create, edit, enable or disable, and delete. */
@Component({
  selector: 'app-schedules-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgTemplateOutlet, MatButton, Banner],
  templateUrl: './schedules-page.html',
  styleUrl: './schedules-page.scss',
})
export class SchedulesPage implements AfterViewInit {
  private readonly service = inject(SchedulesService);
  private readonly dialog = inject(MatDialog);
  private readonly injector = inject(Injector);
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');

  readonly state = signal<SchedulesState>({ kind: 'loading' });
  readonly notice = signal<Notice | null>(null);
  /** Ids of the rows whose toggle is being saved. */
  readonly toggling = signal<ReadonlySet<string>>(new Set());

  protected readonly whenLabel = whenLabel;
  protected readonly scopeLabel = scopeLabel;
  protected readonly serverTime = serverTime;

  constructor() {
    this.load();
  }

  /** Move focus to the page heading after navigation, as the other pages do. */
  ngAfterViewInit(): void {
    this.heading().nativeElement.focus();
  }

  load(): void {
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
