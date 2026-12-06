import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, map, of } from 'rxjs';

import {
  CreateUserFieldErrors,
  CreateUserRequest,
  CreateUserResult,
  ListUsersResult,
  UserRow,
} from './users.model';

export const USERS_URL = '/api/users';

/** User management (admin only). Never errors: every outcome maps to a result. */
@Injectable({ providedIn: 'root' })
export class UsersService {
  private readonly http = inject(HttpClient);

  /** GET /api/users. */
  list(): Observable<ListUsersResult> {
    return this.http.get<{ users?: unknown }>(USERS_URL).pipe(
      map((b): ListUsersResult =>
        Array.isArray(b?.users) && b.users.every(isUserRow)
          ? { kind: 'ok', users: b.users }
          : { kind: 'failed', reason: 'unreachable' },
      ),
      catchError((err: unknown) =>
        of<ListUsersResult>({
          kind: 'failed',
          reason:
            err instanceof HttpErrorResponse && err.status !== 0 && isApiError(err.error)
              ? 'server'
              : 'unreachable',
        }),
      ),
    );
  }

  /** POST /api/users. */
  create(req: CreateUserRequest): Observable<CreateUserResult> {
    return this.http.post<{ user?: unknown }>(USERS_URL, req).pipe(
      map((b): CreateUserResult =>
        isUserRow(b?.user) ? { kind: 'ok', user: b.user } : { kind: 'unreachable' },
      ),
      catchError((err: unknown) => of(toCreateResult(err))),
    );
  }
}

function isApiError(body: unknown): body is { error: string; fields?: unknown } {
  return (
    typeof body === 'object' &&
    body !== null &&
    typeof (body as { error?: unknown }).error === 'string'
  );
}

function isUserRow(u: unknown): u is UserRow {
  const r = u as UserRow;
  return (
    typeof u === 'object' &&
    u !== null &&
    typeof r.username === 'string' &&
    typeof r.createdAt === 'string'
  );
}

function toCreateResult(err: unknown): CreateUserResult {
  if (!(err instanceof HttpErrorResponse) || err.status === 0 || !isApiError(err.error))
    return { kind: 'unreachable' };
  const body = err.error;
  const hasFields = typeof body.fields === 'object' && body.fields !== null;
  if (
    (err.status === 400 && body.error === 'validation') ||
    (err.status === 409 && body.error === 'username_taken')
  ) {
    if (hasFields) return { kind: 'field-errors', fields: body.fields as CreateUserFieldErrors };
  }
  return { kind: 'server-error' };
}
