import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject, signal } from '@angular/core';
import { Observable, catchError, finalize, map, of, shareReplay, tap } from 'rxjs';

import { FieldErrors, SetupRequest, SetupResult, SetupStatus } from './setup.model';

export const SETUP_URL = '/api/setup';

@Injectable({ providedIn: 'root' })
export class SetupService {
  private readonly http = inject(HttpClient);
  private inFlight: Observable<boolean | null> | null = null;

  /** undefined until loaded; null when GET /api/setup failed. */
  readonly required = signal<boolean | null | undefined>(undefined);

  /**
   * Whether first-run setup is still required. One HTTP call per app load; a
   * failed call isn't cached, so the next navigation tries again. Never errors.
   */
  load(): Observable<boolean | null> {
    const known = this.required();
    if (typeof known === 'boolean') return of(known);
    this.inFlight ??= this.http.get<SetupStatus>(SETUP_URL).pipe(
      map((s) => (typeof s?.required === 'boolean' ? s.required : null)),
      catchError(() => of(null)),
      tap((v) => this.required.set(v)),
      finalize(() => (this.inFlight = null)),
      shareReplay({ bufferSize: 1, refCount: false }),
    );
    return this.inFlight;
  }

  /** POST /api/setup. Never errors: every outcome maps to a SetupResult. */
  submit(req: SetupRequest): Observable<SetupResult> {
    return this.http.post<unknown>(SETUP_URL, req).pipe(
      map((): SetupResult => ({ kind: 'created' })),
      catchError((err: unknown) => of(toResult(err))),
    );
  }

  /** Setup finished (here or elsewhere): stop redirecting to /setup. */
  markDone(): void {
    this.required.set(false);
  }
}

function toResult(err: unknown): SetupResult {
  if (!(err instanceof HttpErrorResponse) || err.status === 0) return { kind: 'unreachable' };
  const body = err.error as { error?: unknown; fields?: unknown } | null;
  if (typeof body !== 'object' || body === null || typeof body.error !== 'string') return { kind: 'unreachable' };
  if (err.status === 409) return { kind: 'already-set-up' };
  if (err.status === 400 && body.error === 'validation' && typeof body.fields === 'object' && body.fields !== null) {
    return { kind: 'invalid', fields: body.fields as FieldErrors };
  }
  return { kind: 'server-error' };
}
