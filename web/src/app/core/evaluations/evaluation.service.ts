import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, map, of } from 'rxjs';

import { isRuntimeUnavailable } from '../runtime/runtime.model';
import {
  EVALUATIONS_URL,
  GetEvaluationResult,
  ListEvaluationsResult,
  StartEvaluationResult,
  evaluationUrl,
  evaluationsForImageUrl,
  isEvaluation,
} from './evaluations.model';

type Failed = { kind: 'failed'; reason: 'server' | 'unreachable' };
const UNREACHABLE: Failed = { kind: 'failed', reason: 'unreachable' };

/** Candidate-tag evaluations (story 017). Never errors: every outcome maps to a result. */
@Injectable({ providedIn: 'root' })
export class EvaluationService {
  private readonly http = inject(HttpClient);

  /** POST /api/evaluations: evaluate tag against the image whose tag ref is. */
  start(imageId: string, ref: string, tag: string): Observable<StartEvaluationResult> {
    return this.http.post<unknown>(EVALUATIONS_URL, { imageId, ref, tag }).pipe(
      map((b): StartEvaluationResult => {
        const created = (b as { created?: unknown } | null)?.created;
        return isEvaluation(b) && typeof created === 'boolean'
          ? { kind: 'ok', evaluation: b, created }
          : UNREACHABLE;
      }),
      catchError((err: unknown) => {
        if (err instanceof HttpErrorResponse) {
          if (isRuntimeUnavailable(err.status, err.error))
            return of({ kind: 'runtime-down' } as const);
          const code = (err.error as { error?: unknown } | null)?.error;
          if (err.status === 400 && code === 'invalid_request')
            return of({ kind: 'invalid' } as const);
          if (err.status === 404 && code === 'image_not_found')
            return of({ kind: 'image-gone' } as const);
        }
        return of(toFailed(err));
      }),
    );
  }

  /** GET /api/evaluations/{id}. */
  get(id: string): Observable<GetEvaluationResult> {
    return this.fetch(evaluationUrl(id));
  }

  /** GET /api/evaluations/{id}?rows=all: with every row of each group, for exports. */
  getAll(id: string): Observable<GetEvaluationResult> {
    return this.fetch(`${evaluationUrl(id)}?rows=all`);
  }

  private fetch(url: string): Observable<GetEvaluationResult> {
    return this.http.get<unknown>(url).pipe(
      map((b): GetEvaluationResult =>
        isEvaluation(b) ? { kind: 'ok', evaluation: b } : UNREACHABLE,
      ),
      catchError((err: unknown) =>
        of<GetEvaluationResult>(
          err instanceof HttpErrorResponse && err.status === 404
            ? { kind: 'not-found' }
            : toFailed(err),
        ),
      ),
    );
  }

  /** GET /api/evaluations?imageId=…: newest per candidate tag, newest first. */
  listForImage(imageId: string): Observable<ListEvaluationsResult> {
    return this.http.get<{ evaluations?: unknown }>(evaluationsForImageUrl(imageId)).pipe(
      map((b): ListEvaluationsResult =>
        Array.isArray(b?.evaluations) && b.evaluations.every(isEvaluation)
          ? { kind: 'ok', evaluations: b.evaluations }
          : UNREACHABLE,
      ),
      catchError((err: unknown) => of<ListEvaluationsResult>(toFailed(err))),
    );
  }
}

function toFailed(err: unknown): Failed {
  if (!(err instanceof HttpErrorResponse) || err.status === 0) return UNREACHABLE;
  const apiError = typeof (err.error as { error?: unknown } | null)?.error === 'string';
  return { kind: 'failed', reason: apiError ? 'server' : 'unreachable' };
}
