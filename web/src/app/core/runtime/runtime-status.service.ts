import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, Signal, inject, signal } from '@angular/core';
import {
  Observable,
  Subscription,
  catchError,
  exhaustMap,
  finalize,
  interval,
  map,
  of,
  takeWhile,
} from 'rxjs';

import { AuthService } from '../auth/auth.service';
import {
  RUNTIME_RETRY_MS,
  RUNTIME_URL,
  RuntimeInfo,
  RuntimeState,
  isRuntimeUnavailable,
} from './runtime.model';

type FetchResult = 'up' | 'down' | 'error';

/**
 * Whether the container runtime is reachable, as the browser knows it.
 * AppShell calls check() when it opens and on every navigation to a runtime
 * page; runtimeInterceptor calls markDown() on any
 * 503 runtime_unavailable. While down, it checks again every
 * RUNTIME_RETRY_MS until the runtime answers or the user signs out.
 */
@Injectable({ providedIn: 'root' })
export class RuntimeStatusService {
  private readonly http = inject(HttpClient);
  private readonly auth = inject(AuthService);
  private readonly _state = signal<RuntimeState>({ kind: 'unknown' });
  private poll?: Subscription;
  private checking = false;

  readonly state: Signal<RuntimeState> = this._state.asReadonly();

  /**
   * GET /api/runtime once, unless a check is already in flight. Errors other
   * than runtime_unavailable leave the state as it was.
   */
  check(): void {
    if (this.checking) return;
    this.checking = true;
    this.fetch()
      .pipe(finalize(() => (this.checking = false)))
      .subscribe();
  }

  /** The runtime didn't answer: show it as down and start polling, unless already polling. */
  markDown(): void {
    if (this._state().kind !== 'down') this._state.set({ kind: 'down' });
    if (this.poll && !this.poll.closed) return;
    this.poll = interval(RUNTIME_RETRY_MS)
      .pipe(
        takeWhile(() => this.auth.user() != null),
        exhaustMap(() => this.fetch()),
        takeWhile((r) => r !== 'up'),
      )
      .subscribe();
  }

  private fetch(): Observable<FetchResult> {
    return this.http.get<RuntimeInfo>(RUNTIME_URL).pipe(
      map((info): FetchResult => {
        if (!isRuntimeInfo(info)) return 'error';
        this._state.set({ kind: 'up', info });
        return 'up';
      }),
      catchError((err: unknown) => {
        if (err instanceof HttpErrorResponse && isRuntimeUnavailable(err.status, err.error)) {
          this.markDown();
          return of<FetchResult>('down');
        }
        return of<FetchResult>('error');
      }),
    );
  }
}

function isRuntimeInfo(v: unknown): v is RuntimeInfo {
  if (typeof v !== 'object' || v === null) return false;
  const r = v as Record<string, unknown>;
  return (
    (r['runtime'] === 'docker' || r['runtime'] === 'podman') && typeof r['version'] === 'string'
  );
}
