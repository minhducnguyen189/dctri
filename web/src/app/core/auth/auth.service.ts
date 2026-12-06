import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject, signal } from '@angular/core';
import { Observable, catchError, finalize, map, of, shareReplay, tap } from 'rxjs';

import { LoginFieldErrors, LoginRequest, LoginResult, LogoutResult, User } from './auth.model';

export const SESSION_URL = '/api/session';
export const LOGIN_URL = '/api/login';
export const LOGOUT_URL = '/api/logout';

/** Lock length the server uses; the fallback when a 429 carries no Retry-After. */
const DEFAULT_LOCK_SEC = 15 * 60;

@Injectable({ providedIn: 'root' })
export class AuthService {
  private readonly http = inject(HttpClient);
  private inFlight: Observable<User | null> | null = null;

  /** undefined until loaded; null when signed out. */
  readonly user = signal<User | null | undefined>(undefined);

  /**
   * The signed-in user, or null. One HTTP call per app load: a 401 is cached
   * as signed out; a network or server error isn't, so the next navigation
   * tries again. Never errors.
   */
  loadSession(): Observable<User | null> {
    const known = this.user();
    if (known !== undefined) return of(known);
    this.inFlight ??= this.http.get<{ user?: User }>(SESSION_URL).pipe(
      map((b) => (isUser(b?.user) ? b.user : null)),
      tap((u) => this.user.set(u)),
      catchError((err: unknown) => {
        if (err instanceof HttpErrorResponse && err.status === 401) this.user.set(null);
        return of(null);
      }),
      finalize(() => (this.inFlight = null)),
      shareReplay({ bufferSize: 1, refCount: false }),
    );
    return this.inFlight;
  }

  /** POST /api/login. Never errors: every outcome maps to a LoginResult. */
  login(req: LoginRequest): Observable<LoginResult> {
    return this.http.post<{ user?: User }>(LOGIN_URL, req).pipe(
      map((b): LoginResult => {
        if (!isUser(b?.user)) return { kind: 'unreachable' };
        this.user.set(b.user);
        return { kind: 'ok', user: b.user };
      }),
      catchError((err: unknown) => of(toLoginResult(err))),
    );
  }

  /** POST /api/logout. A 401 means the session is already gone, which counts as signed out. */
  logout(): Observable<LogoutResult> {
    return this.http.post(LOGOUT_URL, null).pipe(
      map((): LogoutResult => ({ kind: 'ok' })),
      catchError((err: unknown) => {
        if (err instanceof HttpErrorResponse && err.status === 401)
          return of<LogoutResult>({ kind: 'ok' });
        const reason =
          err instanceof HttpErrorResponse && err.status !== 0 ? 'server' : 'unreachable';
        return of<LogoutResult>({ kind: 'failed', reason });
      }),
      tap((r) => {
        if (r.kind === 'ok') this.signedOut();
      }),
    );
  }

  /** Forget the cached state so the next guard reloads it (e.g. right after setup). */
  reset(): void {
    this.user.set(undefined);
  }

  /** The user chose their own password: lift the first-sign-in restriction. */
  passwordChanged(): void {
    this.user.update((u) => (u ? { ...u, mustChangePassword: false } : u));
  }

  /** The server says this user must change their password first. */
  markMustChangePassword(): void {
    this.user.update((u) => (u ? { ...u, mustChangePassword: true } : u));
  }

  /** The session ended (logout, or a 401 mid-use). */
  signedOut(): void {
    this.user.set(null);
  }
}

function isUser(u: unknown): u is User {
  return (
    typeof u === 'object' &&
    u !== null &&
    typeof (u as User).id === 'string' &&
    typeof (u as User).username === 'string'
  );
}

function toLoginResult(err: unknown): LoginResult {
  if (!(err instanceof HttpErrorResponse) || err.status === 0) return { kind: 'unreachable' };
  const body = err.error as { error?: unknown; fields?: unknown; retryAfter?: unknown } | null;
  if (typeof body !== 'object' || body === null || typeof body.error !== 'string')
    return { kind: 'unreachable' };
  if (err.status === 401) return { kind: 'invalid' };
  if (err.status === 429)
    return { kind: 'locked', retryAfterSec: retryAfter(err, body.retryAfter) };
  if (
    err.status === 400 &&
    body.error === 'validation' &&
    typeof body.fields === 'object' &&
    body.fields !== null
  ) {
    return { kind: 'field-errors', fields: body.fields as LoginFieldErrors };
  }
  return { kind: 'server-error' };
}

function retryAfter(err: HttpErrorResponse, fromBody: unknown): number {
  const header = Number(err.headers.get('Retry-After'));
  if (Number.isFinite(header) && header > 0) return header;
  if (typeof fromBody === 'number' && fromBody > 0) return fromBody;
  return DEFAULT_LOCK_SEC;
}
