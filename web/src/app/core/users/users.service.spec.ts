import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { USERS_URL, UsersService } from './users.service';

describe('UsersService', () => {
  let service: UsersService;
  let http: HttpTestingController;
  const bob = {
    id: '0190a000-0000-7000-8000-000000000003',
    username: 'bob',
    isAdmin: false,
    mustChangePassword: true,
    createdAt: '2026-12-08T09:12:03.120Z',
  };
  const req = {
    username: 'bob',
    password: 'initial password',
    passwordConfirm: 'initial password',
  };

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(UsersService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  async function list(status: number, body: object | null) {
    const p = firstValueFrom(service.list());
    const r = http.expectOne(USERS_URL);
    expect(r.request.method).toBe('GET');
    if (status === 0) r.error(new ProgressEvent('error'));
    else if (status === 200) r.flush(body);
    else r.flush(body, { status, statusText: 'x' });
    return p;
  }

  async function create(status: number, body: object | null) {
    const p = firstValueFrom(service.create(req));
    const r = http.expectOne(USERS_URL);
    expect(r.request.method).toBe('POST');
    expect(r.request.body).toEqual(req);
    if (status === 0) r.error(new ProgressEvent('error'));
    else r.flush(body, { status, statusText: 'x' });
    return p;
  }

  it('list: 200 → users', async () => {
    expect(await list(200, { users: [bob] })).toEqual({ kind: 'ok', users: [bob] });
  });

  it('list: 5xx/403 → server; network or malformed → unreachable', async () => {
    expect(await list(500, { error: 'internal' })).toEqual({ kind: 'failed', reason: 'server' });
    expect(await list(403, { error: 'forbidden' })).toEqual({ kind: 'failed', reason: 'server' });
    expect(await list(0, null)).toEqual({ kind: 'failed', reason: 'unreachable' });
    expect(await list(200, { nope: true })).toEqual({ kind: 'failed', reason: 'unreachable' });
    // Ids are UUID strings; a numeric id means an old or foreign server.
    expect(await list(200, { users: [{ ...bob, id: 3 }] })).toEqual({
      kind: 'failed',
      reason: 'unreachable',
    });
  });

  it('create: 201 → the new user', async () => {
    expect(await create(201, { user: bob })).toEqual({ kind: 'ok', user: bob });
  });

  it('create: 400 validation and 409 username_taken → field errors', async () => {
    const v = { username: 'Use 3–32 letters, numbers, dots, dashes or underscores' };
    expect(await create(400, { error: 'validation', fields: v })).toEqual({
      kind: 'field-errors',
      fields: v,
    });
    const t = { username: 'Username already taken' };
    expect(await create(409, { error: 'username_taken', fields: t })).toEqual({
      kind: 'field-errors',
      fields: t,
    });
  });

  it('create: 403, 5xx, bad_request → server-error; network → unreachable', async () => {
    expect(await create(403, { error: 'forbidden' })).toEqual({ kind: 'server-error' });
    expect(await create(500, { error: 'internal' })).toEqual({ kind: 'server-error' });
    expect(await create(400, { error: 'bad_request' })).toEqual({ kind: 'server-error' });
    expect(await create(0, null)).toEqual({ kind: 'unreachable' });
  });

  async function del(status: number, body: object | null) {
    const p = firstValueFrom(service.delete('0190a000-0000-7000-8000-000000000003'));
    const r = http.expectOne(`${USERS_URL}/0190a000-0000-7000-8000-000000000003`);
    expect(r.request.method).toBe('DELETE');
    if (status === 0) r.error(new ProgressEvent('error'));
    else r.flush(body, { status, statusText: 'x' });
    return p;
  }

  it('delete: 204 → ok, 404 → not-found, 409 → self', async () => {
    expect(await del(204, null)).toEqual({ kind: 'ok' });
    expect(await del(404, { error: 'not_found' })).toEqual({ kind: 'not-found' });
    expect(await del(409, { error: 'cannot_delete_self' })).toEqual({ kind: 'self' });
  });

  it('delete: 403, 5xx → server-error; network or non-JSON → unreachable', async () => {
    expect(await del(403, { error: 'forbidden' })).toEqual({ kind: 'server-error' });
    expect(await del(500, { error: 'internal' })).toEqual({ kind: 'server-error' });
    expect(await del(0, null)).toEqual({ kind: 'unreachable' });
    expect(await del(502, null)).toEqual({ kind: 'unreachable' });
  });
});
