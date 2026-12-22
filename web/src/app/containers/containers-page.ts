import { DatePipe } from '@angular/common';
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
  untracked,
  viewChild,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { MatButton } from '@angular/material/button';
import { MatDialog } from '@angular/material/dialog';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Subscription, map } from 'rxjs';

import {
  ContainerAction,
  ContainerActionResult,
  ContainerRow,
} from '../core/containers/containers.model';
import { ContainersService } from '../core/containers/containers.service';
import { imageRouteId } from '../core/images/images.model';
import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
import { Banner } from '../shared/banner/banner';
import { StatusChip } from '../shared/status-chip/status-chip';
import {
  ActionNotice,
  RowAction,
  actionsFor,
  ariaLabel,
  busyLabel,
  noticeFor,
} from './container-actions';
import { splitImageRef, stateTone, visibleContainers } from './container-filters';
import {
  RemoveContainerDialog,
  RemoveContainerDialogData,
  RemoveContainerDialogResult,
} from './remove-container-dialog';

export type ContainersState =
  | { kind: 'loading' }
  | { kind: 'ok'; containers: ContainerRow[] }
  | { kind: 'runtime-down' }
  | { kind: 'error'; reason: 'server' | 'unreachable' };

/** What the content area shows once the list has loaded. */
export type ContainersView = 'empty' | 'filtered-empty' | 'table';

/** Query param that turns "Show stopped" off: /containers?stopped=0. Absent (or any other value) means on. */
export const STOPPED_PARAM = 'stopped';

/**
 * Every container on the host (story 009), with its image, state, ports and
 * compose project. "Show stopped" (on by default, kept in ?stopped=0) hides
 * exited, created, dead and removing containers. Images on the host link to
 * their detail page.
 *
 * Each row can be started, stopped, restarted or removed (story 019), except
 * dctri's own container. After an action the list is reloaded in place and a
 * banner reports the outcome.
 */
@Component({
  selector: 'app-containers-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [DatePipe, MatButton, RouterLink, Banner, StatusChip],
  templateUrl: './containers-page.html',
  styleUrl: './containers-page.scss',
})
export class ContainersPage implements AfterViewInit {
  private readonly containers = inject(ContainersService);
  private readonly runtime = inject(RuntimeStatusService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly dialog = inject(MatDialog);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');
  private request?: Subscription;
  private readonly actions = new Set<Subscription>();

  /** The action running on each container, by id. */
  readonly busy = signal<Readonly<Record<string, ContainerAction>>>({});
  /** The banner above the heading after an action. */
  readonly notice = signal<ActionNotice | null>(null);

  readonly state = signal<ContainersState>({ kind: 'loading' });
  readonly showStopped = toSignal(
    this.route.queryParamMap.pipe(map((p) => p.get(STOPPED_PARAM) !== '0')),
    { initialValue: this.route.snapshot.queryParamMap.get(STOPPED_PARAM) !== '0' },
  );

  readonly all = computed(() => {
    const s = this.state();
    return s.kind === 'ok' ? s.containers : [];
  });
  readonly visible = computed(() => visibleContainers(this.all(), this.showStopped()));
  readonly running = computed(() => this.all().filter((c) => c.state === 'running').length);
  readonly hidden = computed(() => this.all().length - this.visible().length);

  readonly view = computed<ContainersView>(() => {
    if (this.all().length === 0) return 'empty';
    return this.visible().length === 0 ? 'filtered-empty' : 'table';
  });

  /** "5 containers, 2 running." plus " Hiding 2 stopped." while filtered. */
  readonly summary = computed(() => {
    if (this.view() === 'empty') return 'Every container on this host, running or stopped.';
    const n = this.all().length;
    const base = `${n} ${n === 1 ? 'container' : 'containers'}, ${this.running()} running.`;
    return this.hidden() > 0 ? `${base} Hiding ${this.hidden()} stopped.` : base;
  });

  protected readonly stateTone = stateTone;
  protected readonly splitImageRef = splitImageRef;
  protected readonly imageRouteId = imageRouteId;
  protected readonly actionsFor = actionsFor;
  protected readonly busyLabel = busyLabel;
  protected readonly ariaLabel = ariaLabel;

  constructor() {
    this.load();
    // Story 007 polls while the runtime is down; when it's back, reload.
    effect(() => {
      const up = this.runtime.state().kind === 'up';
      if (up && untracked(this.state).kind === 'runtime-down') untracked(() => this.load());
    });
    inject(DestroyRef).onDestroy(() => {
      this.request?.unsubscribe();
      this.actions.forEach((a) => a.unsubscribe());
    });
  }

  /** Move focus to the page heading after navigation, as the other pages do. */
  ngAfterViewInit(): void {
    this.heading().nativeElement.focus();
  }

  load(): void {
    this.state.set({ kind: 'loading' });
    this.fetch();
  }

  /**
   * Reload without the skeleton: the table stays until the new list arrives
   * (after an action). focusId then moves focus to that row's first usable
   * action, or to the heading if the row is gone.
   */
  refresh(focusId?: string): void {
    this.fetch(focusId);
  }

  private fetch(focusId?: string): void {
    this.request?.unsubscribe();
    this.request = this.containers.list().subscribe((r) => {
      if (focusId !== undefined) {
        afterNextRender(() => this.focusRow(focusId), { injector: this.injector });
      }
      switch (r.kind) {
        case 'ok':
          this.state.set({ kind: 'ok', containers: r.containers });
          break;
        case 'runtime-down':
          this.state.set({ kind: 'runtime-down' });
          break;
        default:
          this.state.set({ kind: 'error', reason: r.reason });
      }
    });
  }

  /** A row button was clicked. Disabled (aria-disabled) and busy rows ignore it. */
  run(c: ContainerRow, a: RowAction, trigger: HTMLElement): void {
    if (!a.enabled || this.busy()[c.id]) return;
    if (a.action === 'remove') {
      this.openRemove(c, trigger);
      return;
    }
    this.setBusy(c.id, a.action);
    const sub = this.containers.act(c.id, a.action).subscribe((r) => {
      this.actions.delete(sub);
      this.setBusy(c.id, null);
      this.finish(c, a.action, r);
    });
    this.actions.add(sub);
  }

  private openRemove(c: ContainerRow, trigger: HTMLElement): void {
    this.setBusy(c.id, 'remove');
    this.dialog
      .open<RemoveContainerDialog, RemoveContainerDialogData, RemoveContainerDialogResult>(
        RemoveContainerDialog,
        {
          data: { container: c },
          role: 'alertdialog',
          autoFocus: 'input',
          restoreFocus: false,
          ariaLabelledBy: 'remove-container-title',
          width: '460px',
          maxWidth: 'calc(100vw - 32px)',
        },
      )
      .afterClosed()
      .subscribe((result) => {
        this.setBusy(c.id, null);
        switch (result) {
          case undefined:
            trigger.focus();
            return;
          case 'removed':
            this.finish(c, 'remove', { kind: 'ok' });
            return;
          case 'gone':
            this.finish(c, 'remove', { kind: 'not-found' });
            return;
          case 'runtime-down':
            this.finish(c, 'remove', { kind: 'runtime-down' });
            return;
          case 'failed': // the dialog showed the error; just show the real state
            this.refresh(c.id);
            return;
        }
      });
  }

  /** Banner, then the runtime's real state (AC 4: also after a failure). */
  private finish(c: ContainerRow, action: ContainerAction, r: ContainerActionResult): void {
    if (r.kind === 'runtime-down') {
      // runtimeInterceptor marked the runtime down; the effect reloads when it's back.
      this.notice.set(null);
      this.request?.unsubscribe();
      this.state.set({ kind: 'runtime-down' });
      return;
    }
    this.notice.set(noticeFor(action, c.name, r));
    this.refresh(c.id);
  }

  private setBusy(id: string, action: ContainerAction | null): void {
    this.busy.update((b) => {
      const next = { ...b };
      if (action) next[id] = action;
      else delete next[id];
      return next;
    });
  }

  private focusRow(id: string): void {
    const row = this.host.nativeElement.querySelector<HTMLElement>(`tr[data-id="${id}"]`);
    const button = row?.querySelector<HTMLElement>(
      'button[data-action]:not([aria-disabled="true"])',
    );
    if (!row || !button) {
      this.heading().nativeElement.focus();
      return;
    }
    // The Actions cell is sticky: scrolling to the button itself would slide
    // the table sideways and hide the names. Bring the row in from its start.
    button.focus({ preventScroll: true });
    row.scrollIntoView?.({ block: 'nearest', inline: 'start' });
  }

  /** Write the setting to the URL, so refresh and back keep it, without a history entry per click. */
  setShowStopped(on: boolean): void {
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams: { [STOPPED_PARAM]: on ? null : '0' },
      queryParamsHandling: 'merge',
      replaceUrl: true,
    });
  }
}
