import { DOCUMENT } from '@angular/common';
import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, computed, inject, signal } from '@angular/core';
import {
  Observable,
  Subscription,
  catchError,
  exhaustMap,
  map,
  merge,
  of,
  takeWhile,
  tap,
  timeout,
  timer,
} from 'rxjs';

import {
  CheckProblem,
  UPDATE_CHECK_URL,
  UPDATE_LOST_MS,
  UPDATE_POLL_MS,
  UPDATE_RECHECK_MS,
  UPDATE_REFRESH_MS,
  UPDATE_URL,
  UpdateInfo,
  UpdateProblem,
  isUpdateInfo,
} from './update.model';

/** Session storage key: the version this tab has just updated dctri to. */
const UPDATED_KEY = 'dctri-updated-to';

/** New dctri versions, and the update to one. Requests never error. */
@Injectable({ providedIn: 'root' })
export class UpdateService {
  private readonly http = inject(HttpClient);
  private readonly window = inject(DOCUMENT).defaultView;

  private readonly _info = signal<UpdateInfo | null>(null);
  private readonly _silent = signal(false);
  private readonly _lost = signal(false);
  private poll?: Subscription;
  private startedHere = false;
  private answeredAt = 0;

  /** null until the first answer. */
  readonly info = this._info.asReadonly();
  /** An update runs and dctri doesn't answer: it is being replaced. */
  readonly silent = this._silent.asReadonly();
  /** It hasn't answered for UPDATE_LOST_MS. */
  readonly lost = this._lost.asReadonly();
  readonly running = computed(() => this._info()?.update?.status === 'running');

  /** Asks now, after a minute and every hour, while subscribed. */
  watch(): Observable<unknown> {
    return merge(timer(0, UPDATE_REFRESH_MS), timer(UPDATE_RECHECK_MS)).pipe(
      exhaustMap(() => this.load()),
    );
  }

  /** POST /api/update. null: it started. */
  start(): Observable<UpdateProblem | null> {
    return this.http.post<unknown>(UPDATE_URL, null).pipe(
      map((b): UpdateProblem | null => {
        if (!isUpdateInfo(b)) return { kind: 'server' };
        this.startedHere = true;
        this.show(b);
        return null;
      }),
      catchError((err: unknown) => {
        const problem = toProblem(err);
        if (problem) return of(problem);
        this.startedHere = true; // already running, from another tab
        return this.load().pipe(map(() => null));
      }),
    );
  }

  /** POST /api/update/check: look for a new release now. null: it worked, see info. */
  check(): Observable<CheckProblem | null> {
    return this.http.post<unknown>(UPDATE_CHECK_URL, null).pipe(
      map((b): CheckProblem | null => {
        if (!isUpdateInfo(b)) return 'server';
        this.show(b);
        return null;
      }),
      catchError((err: unknown) => {
        if (!(err instanceof HttpErrorResponse) || err.status === 0)
          return of('unreachable' as const);
        const body = err.error as { error?: unknown } | null;
        return of(body?.error === 'check_failed' ? ('registry' as const) : ('server' as const));
      }),
    );
  }

  /** The version this tab updated to just before the page was reloaded; only once. */
  takeUpdated(): string | null {
    const version = this.window?.sessionStorage.getItem(UPDATED_KEY) ?? null;
    this.window?.sessionStorage.removeItem(UPDATED_KEY);
    return version;
  }

  /** Emits whether dctri answered. */
  private load(): Observable<boolean> {
    return this.http.get<unknown>(UPDATE_URL).pipe(
      timeout(10_000),
      map((b) => {
        if (!isUpdateInfo(b)) return false;
        this.show(b);
        return true;
      }),
      catchError(() => of(false)),
    );
  }

  private show(info: UpdateInfo): void {
    this.answeredAt = Date.now();
    this._silent.set(false);
    this._lost.set(false);
    this._info.set(info);
    if (info.update?.status === 'running') this.follow();
    else if (info.update?.status === 'succeeded' && this.startedHere) this.reload(info.update.to);
  }

  private follow(): void {
    if (this.poll && !this.poll.closed) return;
    this.poll = timer(UPDATE_POLL_MS, UPDATE_POLL_MS)
      .pipe(
        exhaustMap(() => this.load()),
        tap((answered) => {
          if (answered) return;
          this._silent.set(true);
          if (Date.now() - this.answeredAt >= UPDATE_LOST_MS) this._lost.set(true);
        }),
        takeWhile(() => this.running()),
      )
      .subscribe();
  }

  /** The new version comes with its own UI. */
  private reload(version: string): void {
    this.startedHere = false;
    this.window?.sessionStorage.setItem(UPDATED_KEY, version);
    this.window?.location.reload();
  }
}

/** null: an update is already running. */
function toProblem(err: unknown): UpdateProblem | null {
  if (!(err instanceof HttpErrorResponse) || err.status === 0) return { kind: 'unreachable' };
  const body = err.error as { error?: unknown; reason?: unknown } | null;
  switch (body?.error) {
    case 'update_running':
    case 'updating':
      return null;
    case 'scan_running':
      return { kind: 'busy', what: 'scan' };
    case 'evaluation_running':
      return { kind: 'busy', what: 'evaluation' };
    case 'pull_running':
      return { kind: 'busy', what: 'pull' };
    case 'upgrade_running':
      return { kind: 'busy', what: 'upgrade' };
    case 'cannot_update':
      return { kind: 'cannot', reason: String(body.reason) };
    case 'no_update':
      return { kind: 'no-update' };
    default:
      return { kind: 'server' };
  }
}
