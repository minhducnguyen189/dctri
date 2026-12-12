import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { hexId, job } from './scans.fixtures';
import { SCANS_LATEST_URL, SCANS_URL } from './scans.model';
import { ScansService } from './scans.service';

function respond(
  r: ReturnType<HttpTestingController['expectOne']>,
  status: number,
  body: unknown,
): void {
  if (status === 0) r.error(new ProgressEvent('error'));
  else if (status < 300) r.flush(body as object, { status, statusText: 'x' });
  else r.flush(body as object, { status, statusText: 'x' });
}

describe('ScansService', () => {
  let service: ScansService;
  let http: HttpTestingController;
  const succeeded = job({
    status: 'succeeded',
    counts: { critical: 0, high: 2, medium: 5, low: 1, unknown: 0 },
    startedAt: '2026-12-12T10:14:05.000Z',
    finishedAt: '2026-12-12T10:14:47.000Z',
  });

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(ScansService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  describe('enqueue', () => {
    async function enqueue(status: number, body: unknown) {
      const p = firstValueFrom(service.enqueue([hexId('a'), hexId('b')]));
      const r = http.expectOne(SCANS_URL);
      expect(r.request.method).toBe('POST');
      expect(r.request.body).toEqual({ imageIds: [hexId('a'), hexId('b')] });
      respond(r, status, body);
      return p;
    }

    it('returns the jobs and missing ids on 202', async () => {
      const body = { jobs: [{ ...job(), created: true }], missing: [hexId('b')] };
      expect(await enqueue(202, body)).toEqual({ kind: 'ok', ...body });
    });

    it('maps 503 runtime_unavailable to runtime-down', async () => {
      expect(await enqueue(503, { error: 'runtime_unavailable' })).toEqual({
        kind: 'runtime-down',
      });
    });

    it('maps API errors to server and network or non-API errors to unreachable', async () => {
      expect(await enqueue(500, { error: 'internal' })).toEqual({
        kind: 'failed',
        reason: 'server',
      });
      expect(await enqueue(0, null)).toEqual({ kind: 'failed', reason: 'unreachable' });
      expect(await enqueue(502, '<html>')).toEqual({ kind: 'failed', reason: 'unreachable' });
    });

    it('rejects a malformed body', async () => {
      expect(await enqueue(202, { jobs: [job()], missing: [] })).toEqual({
        kind: 'failed',
        reason: 'unreachable',
      }); // no created flag
      expect(await enqueue(202, { jobs: [] })).toEqual({ kind: 'failed', reason: 'unreachable' });
    });
  });

  describe('list', () => {
    async function list(status: number, body: unknown) {
      const p = firstValueFrom(service.list());
      respond(http.expectOne(SCANS_URL), status, body);
      return p;
    }

    it('returns active and recent', async () => {
      const body = { active: [job()], recent: [succeeded, job({ triggeredBy: null })] };
      expect(await list(200, body)).toEqual({ kind: 'ok', ...body });
    });

    it('rejects a job of the wrong shape', async () => {
      expect(await list(200, { active: [{ ...job(), status: 'done' }], recent: [] })).toEqual({
        kind: 'failed',
        reason: 'unreachable',
      });
      expect(
        await list(200, { active: [], recent: [{ ...succeeded, counts: { high: 1 } }] }),
      ).toEqual({ kind: 'failed', reason: 'unreachable' });
    });

    it('maps failures', async () => {
      expect(await list(500, { error: 'internal' })).toEqual({ kind: 'failed', reason: 'server' });
      expect(await list(0, null)).toEqual({ kind: 'failed', reason: 'unreachable' });
    });
  });

  describe('latest', () => {
    it('returns the scans', async () => {
      const p = firstValueFrom(service.latest());
      http.expectOne(SCANS_LATEST_URL).flush({ scans: [succeeded] });
      expect(await p).toEqual({ kind: 'ok', scans: [succeeded] });
    });

    it('maps failures', async () => {
      const p = firstValueFrom(service.latest());
      http
        .expectOne(SCANS_LATEST_URL)
        .flush({ error: 'internal' }, { status: 500, statusText: 'x' });
      expect(await p).toEqual({ kind: 'failed', reason: 'server' });
    });
  });
});
