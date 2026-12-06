import { HttpHeaders, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { AccountService, PASSWORD_URL } from './account.service';

describe('AccountService', () => {
  let service: AccountService;
  let http: HttpTestingController;
  const req = {
    currentPassword: 'initial password',
    newPassword: 'my own password',
    newPasswordConfirm: 'my own password',
  };

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(AccountService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  async function respond(
    status: number,
    body: object | null,
    headers: Record<string, string> = {},
  ) {
    const p = firstValueFrom(service.changePassword(req));
    const r = http.expectOne(PASSWORD_URL);
    expect(r.request.method).toBe('POST');
    expect(r.request.body).toEqual(req);
    if (status === 204) r.flush(null, { status: 204, statusText: 'No Content' });
    else if (status === 0) r.error(new ProgressEvent('error'));
    else r.flush(body, { status, statusText: 'x', headers: new HttpHeaders(headers) });
    return p;
  }

  it('204 → ok', async () => {
    expect(await respond(204, null)).toEqual({ kind: 'ok' });
  });

  it('400 validation → field errors', async () => {
    const fields = { currentPassword: 'Current password is incorrect' };
    expect(await respond(400, { error: 'validation', fields })).toEqual({
      kind: 'field-errors',
      fields,
    });
  });

  it('429 → locked, seconds from Retry-After, then body, then 15 minutes', async () => {
    expect(
      await respond(429, { error: 'locked', retryAfter: 30 }, { 'Retry-After': '120' }),
    ).toEqual({ kind: 'locked', retryAfterSec: 120 });
    expect(await respond(429, { error: 'locked', retryAfter: 30 })).toEqual({
      kind: 'locked',
      retryAfterSec: 30,
    });
    expect(await respond(429, { error: 'locked' })).toEqual({ kind: 'locked', retryAfterSec: 900 });
  });

  it('5xx, 403 and bad_request → server-error; status 0 or non-JSON → unreachable', async () => {
    expect(await respond(500, { error: 'internal' })).toEqual({ kind: 'server-error' });
    expect(await respond(403, { error: 'cross_origin' })).toEqual({ kind: 'server-error' });
    expect(await respond(400, { error: 'bad_request' })).toEqual({ kind: 'server-error' });
    expect(await respond(0, null)).toEqual({ kind: 'unreachable' });
    expect(await respond(502, null)).toEqual({ kind: 'unreachable' });
  });
});
