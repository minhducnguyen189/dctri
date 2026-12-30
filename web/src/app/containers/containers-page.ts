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
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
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
import { RuntimeKind } from '../core/runtime/runtime.model';
import { pollWhile } from '../core/scans/poll';
import { Upgrade, isUpgradeActive } from '../core/upgrades/upgrades.model';
import { UpgradesService } from '../core/upgrades/upgrades.service';
import { Banner } from '../shared/banner/banner';
import { StatusChip } from '../shared/status-chip/status-chip';
import { matchesQuery } from '../shared/table-search/matches-query';
import { TableSearch } from '../shared/table-search/table-search';
import {
  ActionNotice,
  RowAction,
  RowActionKind,
  actionsFor,
  ariaLabel,
  busyLabel,
  noticeFor,
} from './container-actions';
import { splitImageRef, stateTone, visibleContainers } from './container-filters';
import { RecentUpgrades } from './recent-upgrades';
import {
  RemoveContainerDialog,
  RemoveContainerDialogData,
  RemoveContainerDialogResult,
} from './remove-container-dialog';
import { UpgradeDialog, UpgradeDialogData, UpgradeDialogResult } from './upgrade-dialog';
import { oldRowText, progressText, upgradeAnnouncement, upgradeNotice } from './upgrade-messages';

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
 *
 * A running container can be upgraded (story 021): the upgrade runs on the
 * server while its rows show progress, polled here. The result is in a banner
 * for upgrades this page saw running, and in Recent upgrades.
 */
@Component({
  selector: 'app-containers-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [DatePipe, MatButton, RouterLink, Banner, RecentUpgrades, StatusChip, TableSearch],
  templateUrl: './containers-page.html',
  styleUrl: './containers-page.scss',
})
export class ContainersPage implements AfterViewInit {
  private readonly containers = inject(ContainersService);
  private readonly upgradesService = inject(UpgradesService);
  private readonly runtime = inject(RuntimeStatusService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly dialog = inject(MatDialog);
  private readonly injector = inject(Injector);
  private readonly destroyed = inject(DestroyRef);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');
  private request?: Subscription;
  private readonly actions = new Set<Subscription>();

  private upgradesRequest?: Subscription;
  /** Upgrades seen running here, by id: their results get a banner. */
  private readonly tracked = new Set<string>();

  /** The action running on each container, or whose dialog is open, by id. */
  readonly busy = signal<Readonly<Record<string, RowActionKind>>>({});
  /** The banner above the heading after an action. */
  readonly notice = signal<ActionNotice | null>(null);

  /** The newest upgrades, running ones first. After a failed poll the last known ones stay. */
  readonly upgrades = signal<readonly Upgrade[]>([]);
  readonly upgradesFailed = signal(false);
  /** The upgrade whose result the banner shows. Only this or notice is set. */
  readonly ended = signal<{ upgrade: Upgrade; logTail: string } | null>(null);

  readonly state = signal<ContainersState>({ kind: 'loading' });
  readonly showStopped = toSignal(
    this.route.queryParamMap.pipe(map((p) => p.get(STOPPED_PARAM) !== '0')),
    { initialValue: this.route.snapshot.queryParamMap.get(STOPPED_PARAM) !== '0' },
  );

  readonly all = computed(() => {
    const s = this.state();
    return s.kind === 'ok' ? s.containers : [];
  });
  /** The containers "Show stopped" lets through, and those that also match the search. */
  readonly listed = computed(() => visibleContainers(this.all(), this.showStopped()));
  readonly query = signal('');
  readonly visible = computed(() =>
    this.listed().filter((c) =>
      matchesQuery(this.query(), c.name, c.image, c.state, ...c.ports, c.composeProject ?? ''),
    ),
  );
  readonly running = computed(() => this.all().filter((c) => c.state === 'running').length);
  readonly hidden = computed(() => this.all().length - this.listed().length);

  readonly view = computed<ContainersView>(() => {
    if (this.all().length === 0) return 'empty';
    return this.listed().length === 0 ? 'filtered-empty' : 'table';
  });

  /** "5 containers, 2 running." plus " Hiding 2 stopped." while filtered. */
  readonly summary = computed(() => {
    if (this.view() === 'empty') return 'Every container on this host, running or stopped.';
    const n = this.all().length;
    const base = `${n} ${n === 1 ? 'container' : 'containers'}, ${this.running()} running.`;
    return this.hidden() > 0 ? `${base} Hiding ${this.hidden()} stopped.` : base;
  });

  /** Running upgrades by the id of their old and new container. */
  readonly activeByContainer = computed(() => {
    const m = new Map<string, Upgrade>();
    for (const u of this.upgrades().filter(isUpgradeActive)) {
      m.set(u.oldContainerId, u);
      if (u.newContainerId) m.set(u.newContainerId, u);
    }
    return m;
  });
  readonly announcement = computed(() => upgradeAnnouncement(this.upgrades()));
  readonly result = computed(() => {
    const e = this.ended();
    if (!e) return null;
    const s = this.state();
    const rt = this.runtime.state();
    const kind: RuntimeKind = rt.kind === 'up' ? rt.info.runtime : 'docker';
    return upgradeNotice(e.upgrade, e.logTail, s.kind === 'ok' ? s.containers : null, kind);
  });

  protected readonly progressText = progressText;
  protected readonly oldRowText = oldRowText;
  protected readonly stateTone = stateTone;
  protected readonly splitImageRef = splitImageRef;
  protected readonly imageRouteId = imageRouteId;
  protected readonly actionsFor = actionsFor;
  protected readonly busyLabel = busyLabel;
  protected readonly ariaLabel = ariaLabel;

  constructor() {
    this.load();
    this.loadUpgrades();
    pollWhile(
      computed(() => this.activeByContainer().size > 0),
      () => {
        // Let an answer slower than the interval arrive.
        if (this.upgradesRequest?.closed !== false) this.loadUpgrades();
      },
    );
    // Story 007 polls while the runtime is down; when it's back, reload.
    effect(() => {
      const up = this.runtime.state().kind === 'up';
      if (up && untracked(this.state).kind === 'runtime-down') untracked(() => this.load());
    });
    this.destroyed.onDestroy(() => {
      this.request?.unsubscribe();
      this.upgradesRequest?.unsubscribe();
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
      } else {
        this.keepFocus();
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
    if (a.action === 'upgrade') {
      this.openUpgrade(c, trigger);
      return;
    }
    const action = a.action;
    this.setBusy(c.id, action);
    const sub = this.containers.act(c.id, action).subscribe((r) => {
      this.actions.delete(sub);
      this.setBusy(c.id, null);
      this.finish(c, action, r);
    });
    this.actions.add(sub);
  }

  /** The upgrade a row belongs to, and whether the row is the one to show its progress on. */
  upgradeOf(c: ContainerRow): { upgrade: Upgrade; progress: boolean } | null {
    const upgrade = this.activeByContainer().get(c.id);
    if (!upgrade) return null;
    const replaced =
      c.id === upgrade.oldContainerId &&
      this.visible().some((v) => v.id === upgrade.newContainerId);
    return { upgrade, progress: !replaced };
  }

  private openUpgrade(c: ContainerRow, trigger: HTMLElement): void {
    this.setBusy(c.id, 'upgrade');
    this.dialog
      .open<UpgradeDialog, UpgradeDialogData, UpgradeDialogResult>(UpgradeDialog, {
        data: { container: c },
        autoFocus: 'dialog',
        restoreFocus: false,
        ariaLabelledBy: 'upgrade-title',
        width: '560px',
        maxWidth: 'calc(100vw - 32px)',
      })
      .afterClosed()
      .subscribe((result) => {
        this.setBusy(c.id, null);
        switch (result?.kind) {
          case undefined:
            trigger.focus();
            // If the answer to a start got lost, this finds the upgrade.
            this.loadUpgrades();
            return;
          case 'started': {
            const u = result.upgrade;
            this.clearNotices();
            trigger.focus(); // keepFocus then moves on to the progress that replaces it
            this.showUpgrades([u, ...this.upgrades().filter((o) => o.id !== u.id)]);
            return;
          }
          case 'gone':
            this.finish(c, 'remove', { kind: 'not-found' });
            return;
          case 'runtime-down':
            this.runtimeDown();
        }
      });
  }

  loadUpgrades(): void {
    this.upgradesRequest?.unsubscribe();
    this.upgradesRequest = this.upgradesService.list().subscribe((r) => {
      this.upgradesFailed.set(r.kind === 'failed');
      if (r.kind === 'ok') this.showUpgrades(r.upgrades);
    });
  }

  /** Take over a new list: reload the containers when an upgrade moved on, and report ended ones. */
  private showUpgrades(next: readonly Upgrade[]): void {
    const before = new Map(this.upgrades().map((u) => [u.id, u]));
    this.keepFocus();
    this.upgrades.set(next);

    const ended = next.filter((u) => !isUpgradeActive(u) && this.tracked.delete(u.id));
    const active = next.filter(isUpgradeActive);
    active.forEach((u) => this.tracked.add(u.id));
    const moved = active.some((u) => before.get(u.id)?.step !== u.step);
    const shown = this.state().kind;
    if ((moved || ended.length) && (shown === 'ok' || shown === 'error')) this.refresh();

    if (!ended.length) return;
    const newest = ended.reduce((a, b) => ((b.finishedAt ?? '') > (a.finishedAt ?? '') ? b : a));
    if (newest.status !== 'rolled_back' || !newest.hasLog) {
      this.report(newest, '');
      return;
    }
    // The log lines are part of the banner: get them first, so it is announced once.
    this.upgradesService
      .get(newest.id)
      .pipe(takeUntilDestroyed(this.destroyed))
      .subscribe((r) => this.report(newest, r.kind === 'ok' ? r.upgrade.logTail : ''));
  }

  private report(upgrade: Upgrade, logTail: string): void {
    this.notice.set(null);
    this.ended.set({ upgrade, logTail });
  }

  private clearNotices(): void {
    this.notice.set(null);
    this.ended.set(null);
  }

  /**
   * An upgrade swaps a row's buttons for progress and back, and moves between
   * the old and the new container's row. If that removes the focused element,
   * focus follows the upgrade instead of falling back to the page.
   */
  private keepFocus(): void {
    const focused = this.host.nativeElement.ownerDocument.activeElement;
    const row = focused?.closest<HTMLElement>('tr[data-id]');
    if (!row || !this.host.nativeElement.contains(row)) return;
    const id = row.dataset['id']!;
    const upgradeId = row.querySelector<HTMLElement>('[data-upgrade]')?.dataset['upgrade'];
    afterNextRender(
      () => {
        if (focused?.isConnected) return;
        const u = upgradeId
          ? this.upgrades().find((x) => x.id === upgradeId)
          : this.activeByContainer().get(id);
        const progress = this.host.nativeElement.querySelector<HTMLElement>(
          `[data-upgrade="${u?.id}"]`,
        );
        if (progress) progress.focus({ preventScroll: true });
        else
          this.focusRow(u?.status === 'succeeded' ? u.newContainerId : (u?.oldContainerId ?? id));
      },
      { injector: this.injector },
    );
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
      this.runtimeDown();
      return;
    }
    this.clearNotices();
    this.notice.set(noticeFor(action, c.name, r));
    this.refresh(c.id);
    if (r.kind === 'upgrading') this.loadUpgrades(); // started elsewhere
  }

  /** runtimeInterceptor marked the runtime down; the effect reloads when it's back. */
  private runtimeDown(): void {
    this.clearNotices();
    this.request?.unsubscribe();
    this.state.set({ kind: 'runtime-down' });
  }

  private setBusy(id: string, action: RowActionKind | null): void {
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
