import { DatePipe } from '@angular/common';
import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { MatButton } from '@angular/material/button';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Subscription, map } from 'rxjs';

import { ContainerRow } from '../core/containers/containers.model';
import { ContainersService } from '../core/containers/containers.service';
import { imageRouteId } from '../core/images/images.model';
import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
import { Banner } from '../shared/banner/banner';
import { StatusChip } from '../shared/status-chip/status-chip';
import { splitImageRef, stateTone, visibleContainers } from './container-filters';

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
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');
  private request?: Subscription;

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

  constructor() {
    this.load();
    // Story 007 polls while the runtime is down; when it's back, reload.
    effect(() => {
      const up = this.runtime.state().kind === 'up';
      if (up && untracked(this.state).kind === 'runtime-down') untracked(() => this.load());
    });
    inject(DestroyRef).onDestroy(() => this.request?.unsubscribe());
  }

  /** Move focus to the page heading after navigation, as the other pages do. */
  ngAfterViewInit(): void {
    this.heading().nativeElement.focus();
  }

  load(): void {
    this.request?.unsubscribe();
    this.state.set({ kind: 'loading' });
    this.request = this.containers.list().subscribe((r) => {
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
