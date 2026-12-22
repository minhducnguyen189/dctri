import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, map, of } from 'rxjs';

import {
  GetPullResult,
  ListPullsResult,
  PULLS_URL,
  StartPullResult,
  isPullJob,
  pullUrl,
  pullsForRepositoryUrl,
} from './pulls.model';

type Failed = { kind: 'failed'; reason: 'server' | 'unreachable' };
const UNREACHABLE: Failed = { kind: 'failed', reason: 'unreachable' };

/** Image pulls (story 020). Never errors: every outcome maps to a result. */
@Injectable({ providedIn: 'root' })
export class PullService {
  private readonly http = inject(HttpClient);

  /** POST /api/pulls: pull ref ("nginx:1.27.3"); scanAfter queues a scan once pulled. */
  start(ref: string, scanAfter: boolean): Observable<StartPullResult> {
    return this.http.post<unknown>(PULLS_URL, { ref, scanAfter }).pipe(
      map((b): StartPullResult => {
        const created = (b as { created?: unknown } | null)?.created;
        return isPullJob(b) && typeof created === 'boolean'
          ? { kind: 'ok', job: b, created }
          : UNREACHABLE;
      }),
      catchError((err: unknown) => {
        if (err instanceof HttpErrorResponse && err.status === 400) {
          const code = (err.error as { error?: unknown } | null)?.error;
          if (code === 'invalid_request') return of({ kind: 'invalid' } as const);
        }
        return of(toFailed(err));
      }),
    );
  }

  /** GET /api/pulls/{id}. */
  get(id: string): Observable<GetPullResult> {
    return this.http.get<unknown>(pullUrl(id)).pipe(
      map((b): GetPullResult => (isPullJob(b) ? { kind: 'ok', job: b } : UNREACHABLE)),
      catchError((err: unknown) =>
        of<GetPullResult>(
          err instanceof HttpErrorResponse && err.status === 404 ? { kind: 'gone' } : toFailed(err),
        ),
      ),
    );
  }

  /** GET /api/pulls?repository=…: newest per tag, newest first. */
  list(repository: string): Observable<ListPullsResult> {
    return this.http.get<{ pulls?: unknown }>(pullsForRepositoryUrl(repository)).pipe(
      map((b): ListPullsResult =>
        Array.isArray(b?.pulls) && b.pulls.every(isPullJob)
          ? { kind: 'ok', pulls: b.pulls }
          : UNREACHABLE,
      ),
      catchError((err: unknown) => of<ListPullsResult>(toFailed(err))),
    );
  }
}

function toFailed(err: unknown): Failed {
  if (!(err instanceof HttpErrorResponse) || err.status === 0) return UNREACHABLE;
  const apiError = typeof (err.error as { error?: unknown } | null)?.error === 'string';
  return { kind: 'failed', reason: apiError ? 'server' : 'unreachable' };
}
