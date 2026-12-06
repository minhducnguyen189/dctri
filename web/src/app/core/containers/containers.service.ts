import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, map, of } from 'rxjs';

import { isRuntimeUnavailable } from '../runtime/runtime.model';
import {
  CONTAINERS_URL,
  ContainerRow,
  ListContainersResult,
  isContainerState,
} from './containers.model';

/** The host's containers, read live from the container runtime. Never errors: every outcome maps to a result. */
@Injectable({ providedIn: 'root' })
export class ContainersService {
  private readonly http = inject(HttpClient);

  /** GET /api/containers. */
  list(): Observable<ListContainersResult> {
    return this.http.get<{ containers?: unknown }>(CONTAINERS_URL).pipe(
      map((b): ListContainersResult =>
        Array.isArray(b?.containers) && b.containers.every(isContainerRow)
          ? { kind: 'ok', containers: b.containers }
          : { kind: 'failed', reason: 'unreachable' },
      ),
      catchError((err: unknown) => of(toResult(err))),
    );
  }
}

function toResult(err: unknown): ListContainersResult {
  if (!(err instanceof HttpErrorResponse) || err.status === 0) {
    return { kind: 'failed', reason: 'unreachable' };
  }
  if (isRuntimeUnavailable(err.status, err.error)) return { kind: 'runtime-down' };
  const apiError = typeof (err.error as { error?: unknown } | null)?.error === 'string';
  return { kind: 'failed', reason: apiError ? 'server' : 'unreachable' };
}

function isContainerRow(v: unknown): v is ContainerRow {
  if (typeof v !== 'object' || v === null) return false;
  const r = v as Record<string, unknown>;
  return (
    typeof r['id'] === 'string' &&
    typeof r['name'] === 'string' &&
    typeof r['image'] === 'string' &&
    typeof r['imageId'] === 'string' &&
    typeof r['imageExists'] === 'boolean' &&
    isContainerState(r['state']) &&
    typeof r['status'] === 'string' &&
    Array.isArray(r['ports']) &&
    r['ports'].every((p) => typeof p === 'string') &&
    typeof r['composeProject'] === 'string' &&
    (r['created'] === null || typeof r['created'] === 'string')
  );
}
