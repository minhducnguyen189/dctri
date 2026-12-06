import { HttpHeaders, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { AuthService, LOGIN_URL, LOGOUT_URL, SESSION_URL } from './auth.service';

describe('AuthService', () => {
  let service: AuthService;
  let http: HttpTestingController;
  const user = { id: '0190a000-0000-7000-8000-000000000001', username: 'admin', isAdmin: true, mustChangePassword: false };
  const creds = { username: 'admin', password: 'secret' };

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(AuthService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  it('loadSession() makes one request and caches the user', async () => {
    const a = firstValueFrom(service.loadSession());
    const b = firstValueFrom(service.loadSession());
    http.expectOne(SESSION_URL).flush({ user });
    expect(await a).toEqual(user);
    expect(await b).toEqual(user);
    expect(await firstValueFrom(service.loadSession())).toEqual(user);
    http.expectNone(SESSION_URL);
    expect(service.user()).toEqual(user);
  });

  it('loadSession() caches a 401 as signed out', async () => {
    const a = firstValueFrom(service.loadSession());
    http
      .expectOne(SESSION_URL)
      .flush({ error: 'unauthenticated' }, { status: 401, statusText: 'Unauthorized' });
    expect(await a).toBeNull();
    expect(service.user()).toBeNull();
    expect(await firstValueFrom(service.loadSession())).toBeNull();
    http.expectNone(SESSION_URL);
  });

  it('loadSession() maps a network error to null without caching it', async () => {
    const a = firstValueFrom(service.loadSession());
    http.expectOne(SESSION_URL).error(new ProgressEvent('error'));
    expect(await a).toBeNull();
    expect(service.user()).toBeUndefined();
    const b = firstValueFrom(service.loadSession());
    http.expectOne(SESSION_URL).flush({ user });
    expect(await b).toEqual(user);
  });

  async function login(status: number, body: object | string, headers?: Record<string, string>) {
    const p = firstValueFrom(service.login(creds));
    const r = http.expectOne(LOGIN_URL);
    expect(r.request.method).toBe('POST');
    expect(r.request.body).toEqual(creds);
    if (status === 200) r.flush(body);
    else r.flush(body, { status, statusText: 'x', headers: new HttpHeaders(headers ?? {}) });
    return p;
  }

  it('login() 200 → ok and stores the user', async () => {
    expect(await login(200, { user })).toEqual({ kind: 'ok', user });
    expect(service.user()).toEqual(user);
  });

  it('login() 401 → invalid', async () => {
    expect(await login(401, { error: 'invalid_credentials' })).toEqual({ kind: 'invalid' });
  });

  it('login() 429 reads Retry-After, then the body, then defaults to 15 minutes', async () => {
    expect(
      await login(429, { error: 'locked', retryAfter: 600 }, { 'Retry-After': '612' }),
    ).toEqual({
      kind: 'locked',
      retryAfterSec: 612,
    });
    expect(await login(429, { error: 'locked', retryAfter: 600 })).toEqual({
      kind: 'locked',
      retryAfterSec: 600,
    });
    expect(await login(429, { error: 'locked' })).toEqual({ kind: 'locked', retryAfterSec: 900 });
  });

  it('login() 400 validation → field-errors; other 4xx/5xx → server-error', async () => {
    const fields = { username: 'Enter a username' };
    expect(await login(400, { error: 'validation', fields })).toEqual({
      kind: 'field-errors',
      fields,
    });
    expect(await login(400, { error: 'bad_request' })).toEqual({ kind: 'server-error' });
    expect(await login(403, { error: 'cross_origin' })).toEqual({ kind: 'server-error' });
    expect(await login(500, { error: 'internal' })).toEqual({ kind: 'server-error' });
  });

  it('login() network error or non-JSON → unreachable', async () => {
    const p = firstValueFrom(service.login(creds));
    http.expectOne(LOGIN_URL).error(new ProgressEvent('error'));
    expect(await p).toEqual({ kind: 'unreachable' });
    expect(await login(502, '<html>bad gateway</html>')).toEqual({ kind: 'unreachable' });
  });

  it('logout() 204 and 401 → ok and signed out; failures keep the user', async () => {
    service.user.set(user);
    let p = firstValueFrom(service.logout());
    http.expectOne(LOGOUT_URL).flush(null, { status: 204, statusText: 'No Content' });
    expect(await p).toEqual({ kind: 'ok' });
    expect(service.user()).toBeNull();

    service.user.set(user);
    p = firstValueFrom(service.logout());
    http
      .expectOne(LOGOUT_URL)
      .flush({ error: 'unauthenticated' }, { status: 401, statusText: 'x' });
    expect(await p).toEqual({ kind: 'ok' });

    service.user.set(user);
    p = firstValueFrom(service.logout());
    http.expectOne(LOGOUT_URL).flush({ error: 'internal' }, { status: 500, statusText: 'x' });
    expect(await p).toEqual({ kind: 'failed', reason: 'server' });
    expect(service.user()).toEqual(user);

    p = firstValueFrom(service.logout());
    http.expectOne(LOGOUT_URL).error(new ProgressEvent('error'));
    expect(await p).toEqual({ kind: 'failed', reason: 'unreachable' });
  });

  it('reset() forgets the cached user', async () => {
    service.user.set(null);
    service.reset();
    const p = firstValueFrom(service.loadSession());
    http.expectOne(SESSION_URL).flush({ user });
    expect(await p).toEqual(user);
  });
  it('passwordChanged() and markMustChangePassword() flip the flag on the cached user', () => {
    service.user.set({ ...user, mustChangePassword: true });
    service.passwordChanged();
    expect(service.user()?.mustChangePassword).toBe(false);
    service.markMustChangePassword();
    expect(service.user()?.mustChangePassword).toBe(true);
    service.user.set(null);
    service.passwordChanged();
    expect(service.user()).toBeNull();
  });
});
