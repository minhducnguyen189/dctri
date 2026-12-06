import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, map, of } from 'rxjs';

export const PASSWORD_URL = '/api/me/password';

/** Lock length the server uses; the fallback when a 429 carries no Retry-After. */
const DEFAULT_LOCK_SEC = 15 * 60;

/** POST /api/me/password request. */
export interface ChangePasswordRequest {
  currentPassword: string;
  newPassword: string;
  newPasswordConfirm: string;
}

export type ChangePasswordFieldErrors = Partial<Record<keyof ChangePasswordRequest, string>>;

export type ChangePasswordResult =
  | { kind: 'ok' } // 204
  | { kind: 'field-errors'; fields: ChangePasswordFieldErrors } // 400 validation, incl. wrong current password
  | { kind: 'locked'; retryAfterSec: number } // 429
  | { kind: 'server-error' } // 5xx, 403, 413, 415, 400 bad_request
  | { kind: 'unreachable' }; // network error or non-JSON response

/** The signed-in user's own account: used by the forced first-login page and Settings → Password. */
@Injectable({ providedIn: 'root' })
export class AccountService {
  private readonly http = inject(HttpClient);

  /** POST /api/me/password. Never errors: every outcome maps to a ChangePasswordResult. */
  changePassword(req: ChangePasswordRequest): Observable<ChangePasswordResult> {
    return this.http.post(PASSWORD_URL, req).pipe(
      map((): ChangePasswordResult => ({ kind: 'ok' })),
      catchError((err: unknown) => of(toResult(err))),
    );
  }
}

function toResult(err: unknown): ChangePasswordResult {
  if (!(err instanceof HttpErrorResponse) || err.status === 0) return { kind: 'unreachable' };
  const body = err.error as { error?: unknown; fields?: unknown; retryAfter?: unknown } | null;
  if (typeof body !== 'object' || body === null || typeof body.error !== 'string')
    return { kind: 'unreachable' };
  if (err.status === 429) {
    const header = Number(err.headers.get('Retry-After'));
    const fromBody = typeof body.retryAfter === 'number' ? body.retryAfter : 0;
    const secs =
      Number.isFinite(header) && header > 0 ? header : fromBody > 0 ? fromBody : DEFAULT_LOCK_SEC;
    return { kind: 'locked', retryAfterSec: secs };
  }
  if (
    err.status === 400 &&
    body.error === 'validation' &&
    typeof body.fields === 'object' &&
    body.fields !== null
  ) {
    return { kind: 'field-errors', fields: body.fields as ChangePasswordFieldErrors };
  }
  return { kind: 'server-error' };
}
