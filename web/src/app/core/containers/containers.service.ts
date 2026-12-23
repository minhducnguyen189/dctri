import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, map, of } from 'rxjs';

import { isRuntimeUnavailable } from '../runtime/runtime.model';
import {
  CONTAINERS_URL,
  ContainerAction,
  ContainerActionResult,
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

  /** Start, stop, restart (POST …/{id}/{action}) or remove (DELETE …/{id}) one container. */
  act(id: string, action: ContainerAction): Observable<ContainerActionResult> {
    const url = `${CONTAINERS_URL}/${encodeURIComponent(id)}`;
    const req =
      action === 'remove' ? this.http.delete(url) : this.http.post(`${url}/${action}`, null);
    return req.pipe(
      map((): ContainerActionResult => ({ kind: 'ok' })),
      catchError((err: unknown) => of(toActionResult(err))),
    );
  }
}

function toActionResult(err: unknown): ContainerActionResult {
  if (!(err instanceof HttpErrorResponse) || err.status === 0) {
    return { kind: 'failed', reason: 'unreachable' };
  }
  if (isRuntimeUnavailable(err.status, err.error)) return { kind: 'runtime-down' };
  const body = err.error as { error?: unknown; message?: unknown } | null;
  const code = typeof body?.error === 'string' ? body.error : null;
  if (err.status === 404 && code === 'container_not_found') return { kind: 'not-found' };
  if (err.status === 409 && code === 'self_container') return { kind: 'self' };
  if (err.status === 409 && code === 'container_running') return { kind: 'running' };
  if (err.status === 409 && code === 'upgrade_in_progress') return { kind: 'upgrading' };
  if (err.status === 422 && code === 'runtime_error' && typeof body?.message === 'string') {
    return { kind: 'runtime-error', message: body.message };
  }
  return { kind: 'failed', reason: code ? 'server' : 'unreachable' };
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
    (r['created'] === null || typeof r['created'] === 'string') &&
    typeof r['self'] === 'boolean'
  );
}
