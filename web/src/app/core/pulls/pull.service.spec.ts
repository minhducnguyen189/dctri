import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { PULL_ID, pullJob, pulled } from './pulls.fixtures';
import { PULLS_URL, isPullJob, pullUrl, pullsForRepositoryUrl } from './pulls.model';
import { PullService } from './pull.service';

function respond(r: ReturnType<HttpTestingController['expectOne']>, status: number, body: unknown) {
  if (status === 0) r.error(new ProgressEvent('error'));
  else r.flush(body as object, { status, statusText: 'x' });
}

describe('PullService', () => {
  let service: PullService;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(PullService);
    http = TestBed.inject(HttpTestingController);
  });
  afterEach(() => http.verify());

  describe('start', () => {
    async function start(status: number, body: unknown) {
      const p = firstValueFrom(service.start('nginx:1.27.3', true));
      const r = http.expectOne(PULLS_URL);
      expect(r.request.method).toBe('POST');
      expect(r.request.body).toEqual({ ref: 'nginx:1.27.3', scanAfter: true });
      respond(r, status, body);
      return p;
    }

    it('returns the job and created on 202 and 200', async () => {
      const r = await start(202, { ...pullJob(), created: true });
      expect(r.kind).toBe('ok');
      expect(r.kind === 'ok' && r.created).toBe(true);
      const again = await start(200, { ...pullJob(), created: false });
      expect(again.kind === 'ok' && again.created).toBe(false);
    });

    it('maps 400 invalid_request to invalid', async () => {
      expect(await start(400, { error: 'invalid_request', field: 'ref' })).toEqual({
        kind: 'invalid',
      });
    });

    it('maps an API error to server and anything else to unreachable', async () => {
      expect(await start(500, { error: 'internal' })).toEqual({ kind: 'failed', reason: 'server' });
      expect(await start(502, '<html>')).toEqual({ kind: 'failed', reason: 'unreachable' });
      expect(await start(0, null)).toEqual({ kind: 'failed', reason: 'unreachable' });
      expect(await start(202, { id: 1 })).toEqual({ kind: 'failed', reason: 'unreachable' });
    });
  });

  describe('get', () => {
    async function get(status: number, body: unknown) {
      const p = firstValueFrom(service.get(PULL_ID));
      respond(http.expectOne(pullUrl(PULL_ID)), status, body);
      return p;
    }

    it('returns the job', async () => {
      expect(await get(200, pulled())).toEqual({ kind: 'ok', job: pulled() });
    });

    it('maps 404 to gone', async () => {
      expect(await get(404, { error: 'not_found' })).toEqual({ kind: 'gone' });
    });

    it('maps other failures', async () => {
      expect(await get(500, { error: 'internal' })).toEqual({ kind: 'failed', reason: 'server' });
      expect(await get(0, null)).toEqual({ kind: 'failed', reason: 'unreachable' });
    });
  });

  describe('list', () => {
    it('returns the pulls of a repository', async () => {
      const p = firstValueFrom(service.list('ghcr.io/owner/app'));
      const r = http.expectOne(pullsForRepositoryUrl('ghcr.io/owner/app'));
      expect(r.request.urlWithParams).toContain('repository=ghcr.io%2Fowner%2Fapp');
      r.flush({ pulls: [pullJob()] });
      expect(await p).toEqual({ kind: 'ok', pulls: [pullJob()] });
    });

    it('rejects a malformed body', async () => {
      const p = firstValueFrom(service.list('nginx'));
      http.expectOne(pullsForRepositoryUrl('nginx')).flush({ pulls: [{ id: 'x' }] });
      expect(await p).toEqual({ kind: 'failed', reason: 'unreachable' });
    });
  });

  it('isPullJob accepts every fixture state', () => {
    expect(isPullJob(pullJob())).toBe(true);
    expect(isPullJob(pulled())).toBe(true);
    expect(
      isPullJob(pullJob({ status: 'failed', error: { code: 'not_found', message: 'x' } })),
    ).toBe(true);
    expect(isPullJob({ ...pullJob(), status: 'paused' })).toBe(false);
  });
});
