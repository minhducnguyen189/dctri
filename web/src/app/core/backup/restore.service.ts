import { HttpClient, HttpErrorResponse, HttpEvent, HttpEventType } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, filter, map, of } from 'rxjs';

import { ApplyResult, RestoreSource, UploadEvent } from './restore.model';

export const RESTORE_URL: Record<RestoreSource, string> = {
  settings: '/api/restore',
  setup: '/api/setup/restore',
};

/** Restores a backup in two steps. Never errors: every outcome maps to a result. */
@Injectable({ providedIn: 'root' })
export class RestoreService {
  private readonly http = inject(HttpClient);

  /** Uploads a backup for the server to check. Unsubscribing cancels it. */
  upload(source: RestoreSource, file: Blob): Observable<UploadEvent> {
    return this.http
      .post<unknown>(RESTORE_URL[source], file, {
        // Not the browser's guess for the file: the server insists on this type.
        headers: { 'Content-Type': 'application/gzip' },
        observe: 'events',
        reportUploadProgress: true, // throws without withXhr()
      })
      .pipe(
        map(toUploadEvent),
        filter((e) => e !== null),
        catchError((err: unknown) => of(uploadFailure(err))),
      );
  }

  /** Replaces all data with an uploaded backup. Every session ends. */
  apply(source: RestoreSource, id: string): Observable<ApplyResult> {
    return this.http.post(`${RESTORE_URL[source]}/${id}`, null).pipe(
      map((): ApplyResult => ({ kind: 'restored' })),
      catchError((err: unknown) => of(applyFailure(err))),
    );
  }
}

function toUploadEvent(e: HttpEvent<unknown>): UploadEvent | null {
  if (e.type === HttpEventType.UploadProgress) {
    return { kind: 'progress', percent: e.total ? Math.floor((100 * e.loaded) / e.total) : 0 };
  }
  if (e.type !== HttpEventType.Response) return null;
  const b = e.body as { id?: unknown; appVersion?: unknown; createdAt?: unknown } | null;
  if (typeof b?.id !== 'string') return { kind: 'failed', reason: 'unreachable' };
  return {
    kind: 'ready',
    id: b.id,
    appVersion: text(b.appVersion),
    createdAt: Number.isNaN(Date.parse(text(b.createdAt))) ? '' : text(b.createdAt),
  };
}

function uploadFailure(err: unknown): UploadEvent {
  const { status, body } = parse(err);
  switch (body?.error) {
    case 'not_a_backup':
      return { kind: 'rejected', reason: 'not-a-backup' };
    case 'corrupted':
      return { kind: 'rejected', reason: 'corrupted' };
    case 'newer_version':
      return {
        kind: 'rejected',
        reason: 'newer',
        appVersion: text(body.appVersion),
        currentVersion: text(body.currentVersion),
      };
    case 'already_set_up':
      return { kind: 'already-set-up' };
    case 'disk_full':
      return { kind: 'failed', reason: 'disk-full' };
    case 'restoring':
      return { kind: 'failed', reason: 'busy' };
  }
  // Without dctri's JSON the answer is a proxy's, such as its upload limit.
  const unreachable = status === 0 || !body;
  return { kind: 'failed', reason: unreachable ? 'unreachable' : 'server' };
}

function applyFailure(err: unknown): ApplyResult {
  const { body } = parse(err);
  switch (body?.error) {
    case undefined:
      return { kind: 'lost' };
    case 'already_set_up':
      return { kind: 'already-set-up' };
    case 'upgrade_running':
      return { kind: 'failed', reason: 'upgrade-running' };
    case 'restore_not_found':
      return { kind: 'failed', reason: 'expired' };
    case 'restoring':
      return { kind: 'failed', reason: 'busy' };
    default:
      return { kind: 'failed', reason: 'not-restored' };
  }
}

interface ErrorBody {
  error: string;
  appVersion?: unknown;
  currentVersion?: unknown;
}

function parse(err: unknown): { status: number; body: ErrorBody | null } {
  if (!(err instanceof HttpErrorResponse)) return { status: 0, body: null };
  const body = err.error as Partial<ErrorBody> | null;
  return {
    status: err.status,
    body: typeof body === 'object' && typeof body?.error === 'string' ? (body as ErrorBody) : null,
  };
}

function text(v: unknown): string {
  return typeof v === 'string' ? v : '';
}
