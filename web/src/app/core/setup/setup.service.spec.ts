import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { SETUP_URL, SetupService } from './setup.service';

describe('SetupService', () => {
  let service: SetupService;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting()] });
    service = TestBed.inject(SetupService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  const req = { username: 'admin', password: 'twelve chars', passwordConfirm: 'twelve chars' };

  it('load() makes one request and caches the answer', async () => {
    const a = firstValueFrom(service.load());
    const b = firstValueFrom(service.load());
    http.expectOne(SETUP_URL).flush({ required: true });
    expect(await a).toBe(true);
    expect(await b).toBe(true);
    expect(await firstValueFrom(service.load())).toBe(true);
    http.expectNone(SETUP_URL);
    expect(service.required()).toBe(true);
  });

  it('load() maps a failure to null and retries next time', async () => {
    const a = firstValueFrom(service.load());
    http.expectOne(SETUP_URL).error(new ProgressEvent('error'));
    expect(await a).toBeNull();
    expect(service.required()).toBeNull();

    const b = firstValueFrom(service.load());
    http.expectOne(SETUP_URL).flush({ required: false });
    expect(await b).toBe(false);
  });

  it('load() maps a non-JSON body to null', async () => {
    const a = firstValueFrom(service.load());
    http.expectOne(SETUP_URL).flush('<html>');
    expect(await a).toBeNull();
  });

  it('markDone() stops requiring setup', async () => {
    service.markDone();
    expect(await firstValueFrom(service.load())).toBe(false);
    http.expectNone(SETUP_URL);
  });

  it('submit() maps 201 to created', async () => {
    const p = firstValueFrom(service.submit(req));
    const r = http.expectOne(SETUP_URL);
    expect(r.request.method).toBe('POST');
    expect(r.request.body).toEqual(req);
    r.flush({ user: { id: '0190a000-0000-7000-8000-000000000001', username: 'admin', isAdmin: true, mustChangePassword: false } }, { status: 201, statusText: 'Created' });
    expect(await p).toEqual({ kind: 'created' });
  });

  it('submit() maps 400 validation to invalid with fields', async () => {
    const p = firstValueFrom(service.submit(req));
    http
      .expectOne(SETUP_URL)
      .flush({ error: 'validation', fields: { password: 'Password must be at least 12 characters' } }, { status: 400, statusText: 'Bad Request' });
    expect(await p).toEqual({ kind: 'invalid', fields: { password: 'Password must be at least 12 characters' } });
  });

  it('submit() maps 409 to already-set-up', async () => {
    const p = firstValueFrom(service.submit(req));
    http.expectOne(SETUP_URL).flush({ error: 'already_set_up' }, { status: 409, statusText: 'Conflict' });
    expect(await p).toEqual({ kind: 'already-set-up' });
  });

  it('submit() maps 500 and 400 bad_request to server-error', async () => {
    const p = firstValueFrom(service.submit(req));
    http.expectOne(SETUP_URL).flush({ error: 'internal' }, { status: 500, statusText: 'x' });
    expect(await p).toEqual({ kind: 'server-error' });

    const q = firstValueFrom(service.submit(req));
    http.expectOne(SETUP_URL).flush({ error: 'bad_request' }, { status: 400, statusText: 'x' });
    expect(await q).toEqual({ kind: 'server-error' });
  });

  it('submit() maps a network error or non-JSON error page to unreachable', async () => {
    const p = firstValueFrom(service.submit(req));
    http.expectOne(SETUP_URL).error(new ProgressEvent('error'));
    expect(await p).toEqual({ kind: 'unreachable' });

    const q = firstValueFrom(service.submit(req));
    http.expectOne(SETUP_URL).flush('<html>Bad Gateway</html>', { status: 502, statusText: 'x' });
    expect(await q).toEqual({ kind: 'unreachable' });
  });
});
