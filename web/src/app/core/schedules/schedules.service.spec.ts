import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { Observable, firstValueFrom } from 'rxjs';

import { schedule } from './schedules.fixtures';
import { ScheduleInput } from './schedules.model';
import { SCHEDULES_URL, SchedulesService } from './schedules.service';

describe('SchedulesService', () => {
  let service: SchedulesService;
  let http: HttpTestingController;
  const nightly = schedule();
  const url = `${SCHEDULES_URL}/${nightly.id}`;
  const input: ScheduleInput = {
    name: 'nightly',
    frequency: 'daily',
    time: '02:00',
    weekday: null,
    cron: '',
    scope: 'all',
    repositories: [],
    enabled: true,
  };

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(SchedulesService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  async function answer<T>(
    call: Observable<T>,
    method: string,
    at: string,
    status: number,
    body: object | null,
  ): Promise<T> {
    const p = firstValueFrom(call);
    const r = http.expectOne(at);
    expect(r.request.method).toBe(method);
    if (method === 'POST' || method === 'PUT') expect(r.request.body).toEqual(input);
    if (status === 0) r.error(new ProgressEvent('error'));
    else r.flush(body, { status, statusText: 'x' });
    return p;
  }

  const list = (status: number, body: object | null) =>
    answer(service.list(), 'GET', SCHEDULES_URL, status, body);
  const create = (status: number, body: object | null) =>
    answer(service.create(input), 'POST', SCHEDULES_URL, status, body);
  const update = (status: number, body: object | null) =>
    answer(service.update(nightly.id, input), 'PUT', url, status, body);
  const del = (status: number, body: object | null) =>
    answer(service.delete(nightly.id), 'DELETE', url, status, body);

  it('list: 200 → timezone and schedules', async () => {
    expect(await list(200, { timezone: 'Europe/Berlin', schedules: [nightly] })).toEqual({
      kind: 'ok',
      timezone: 'Europe/Berlin',
      schedules: [nightly],
    });
  });

  it('list: API error → server; network or malformed → unreachable', async () => {
    const server = { kind: 'failed', reason: 'server' };
    const unreachable = { kind: 'failed', reason: 'unreachable' };
    expect(await list(500, { error: 'internal' })).toEqual(server);
    expect(await list(403, { error: 'forbidden' })).toEqual(server);
    expect(await list(0, null)).toEqual(unreachable);
    expect(await list(200, { schedules: [nightly] })).toEqual(unreachable);
    expect(
      await list(200, { timezone: 'UTC', schedules: [{ ...nightly, frequency: 'hourly' }] }),
    ).toEqual(unreachable);
  });

  it('list: a last run without pending or error → unreachable', async () => {
    const { pending: _p, ...noPending } = nightly.lastRun!;
    const { error: _e, ...noError } = nightly.lastRun!;
    for (const lastRun of [noPending, noError]) {
      expect(await list(200, { timezone: 'UTC', schedules: [{ ...nightly, lastRun }] })).toEqual({
        kind: 'failed',
        reason: 'unreachable',
      });
    }
  });

  it('create and update: the saved schedule', async () => {
    expect(await create(201, { schedule: nightly })).toEqual({ kind: 'ok', schedule: nightly });
    expect(await update(200, { schedule: nightly })).toEqual({ kind: 'ok', schedule: nightly });
    expect(await create(201, {})).toEqual({ kind: 'unreachable' });
  });

  it('save: 400 validation and 409 name_taken → field errors', async () => {
    const cron = { cron: 'Invalid cron expression: hour must be 0–23' };
    expect(await create(400, { error: 'validation', fields: cron })).toEqual({
      kind: 'field-errors',
      fields: cron,
    });
    const name = { name: 'A schedule with this name already exists' };
    expect(await update(409, { error: 'name_taken', fields: name })).toEqual({
      kind: 'field-errors',
      fields: name,
    });
  });

  it('save: 404 → not-found; other API errors → server-error; network → unreachable', async () => {
    expect(await update(404, { error: 'not_found' })).toEqual({ kind: 'not-found' });
    expect(await create(400, { error: 'bad_request' })).toEqual({ kind: 'server-error' });
    expect(await create(500, { error: 'internal' })).toEqual({ kind: 'server-error' });
    expect(await create(0, null)).toEqual({ kind: 'unreachable' });
    expect(await update(502, null)).toEqual({ kind: 'unreachable' });
  });

  it('delete: each outcome', async () => {
    expect(await del(204, null)).toEqual({ kind: 'ok' });
    expect(await del(404, { error: 'not_found' })).toEqual({ kind: 'not-found' });
    expect(await del(500, { error: 'internal' })).toEqual({ kind: 'server-error' });
    expect(await del(0, null)).toEqual({ kind: 'unreachable' });
  });
});
