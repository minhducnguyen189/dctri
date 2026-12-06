import { ChangeDetectionStrategy, Component, ElementRef, computed, inject, signal, viewChild } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { MatButton } from '@angular/material/button';
import { Subject, finalize, startWith, switchMap } from 'rxjs';

import { Health, HealthCheck } from '../core/health/health.model';
import { HealthService } from '../core/health/health.service';
import { SETUP_DOCS_URL, runtimeLabel } from '../core/runtime/runtime.model';
import { Banner } from '../shared/banner/banner';
import { CenteredCardLayout } from '../shared/centered-card-layout/centered-card-layout';
import { ChipTone, StatusChip } from '../shared/status-chip/status-chip';

export type StatusState = { kind: 'loading' } | HealthCheck;

interface Row {
  label: string;
  tone: ChipTone;
  value: string;
}

/** Show the skeleton only if loading takes longer than this, to avoid a flash. */
export const SKELETON_DELAY_MS = 300;

const TITLES: Record<StatusState['kind'], [title: string, subtitle: string]> = {
  loading: ['Checking status…', 'Asking the server how it’s doing.'],
  ok: ['dctri is running', 'Everything is connected.'],
  'runtime-unavailable': ['dctri is running', 'The container runtime isn’t connected yet.'],
  'db-error': ['Database problem', 'The server is up but can’t use its database.'],
  'server-unreachable': ['Can’t reach the dctri server', 'The page loaded, but the server stopped answering.'],
};

@Component({
  selector: 'app-status-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [CenteredCardLayout, StatusChip, Banner, MatButton],
  templateUrl: './status-page.html',
  styleUrl: './status-page.scss',
})
export class StatusPage {
  private readonly healthService = inject(HealthService);
  private readonly refresh$ = new Subject<void>();
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');
  private userRefresh = false;

  protected readonly docsUrl = SETUP_DOCS_URL;
  readonly state = signal<StatusState>({ kind: 'loading' });
  protected readonly showSkeleton = signal(false);

  protected readonly title = computed(() => TITLES[this.state().kind][0]);
  protected readonly subtitle = computed(() => TITLES[this.state().kind][1]);
  protected readonly version = computed(() => {
    const s = this.state();
    return 'health' in s ? s.health.version : '—';
  });
  protected readonly rows = computed<Row[] | null>(() => rowsFor(this.state()));

  constructor() {
    this.refresh$
      .pipe(
        startWith(undefined),
        switchMap(() => {
          this.state.set({ kind: 'loading' });
          this.showSkeleton.set(false);
          const timer = setTimeout(() => this.showSkeleton.set(true), SKELETON_DELAY_MS);
          return this.healthService.check().pipe(finalize(() => clearTimeout(timer)));
        }),
        takeUntilDestroyed(),
      )
      .subscribe((result) => {
        this.state.set(result);
        if (this.userRefresh) {
          // The Retry button disappears while loading; keep keyboard focus on the card.
          this.userRefresh = false;
          queueMicrotask(() => this.heading().nativeElement.focus());
        }
      });
  }

  refresh(): void {
    this.userRefresh = true;
    this.refresh$.next();
  }
}

function runtimeRow(h: Health): Row {
  return h.runtime !== 'unavailable'
    ? { label: 'Container runtime', tone: 'ok', value: runtimeLabel({ runtime: h.runtime, version: h.runtimeVersion }) }
    : { label: 'Container runtime', tone: 'warn', value: 'Not reachable' };
}

function rowsFor(s: StatusState): Row[] | null {
  const serverOk: Row = { label: 'Server', tone: 'ok', value: 'OK' };
  switch (s.kind) {
    case 'loading':
      return null;
    case 'ok':
    case 'runtime-unavailable':
      return [serverOk, { label: 'Database', tone: 'ok', value: 'OK' }, runtimeRow(s.health)];
    case 'db-error':
      return [serverOk, { label: 'Database', tone: 'bad', value: 'Error' }, runtimeRow(s.health)];
    case 'server-unreachable':
      return [
        { label: 'Server', tone: 'bad', value: 'Unreachable' },
        { label: 'Database', tone: 'neutral', value: 'Unknown' },
        { label: 'Container runtime', tone: 'neutral', value: 'Unknown' },
      ];
  }
}
