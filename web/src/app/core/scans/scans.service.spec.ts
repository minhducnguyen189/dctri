import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { NEWER_ID, OLDER_ID, comparison, detail, finding, hexId, job } from './scans.fixtures';
import {
  SCANS_LATEST_URL,
  SCANS_URL,
  isFinding,
  scanCompareUrl,
  scanHistoryUrl,
  scanUrl,
} from './scans.model';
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

  describe('log', () => {
    async function log(status: number, body: unknown) {
      const p = firstValueFrom(service.log(job().id));
      respond(http.expectOne(`${scanUrl(job().id)}/log`), status, body);
      return p;
    }

    it('maps each answer', async () => {
      expect(await log(200, { log: 'a' })).toEqual({ kind: 'ok', log: 'a' });
      expect(await log(200, {})).toEqual({ kind: 'failed', reason: 'unreachable' });
      expect(await log(500, { error: 'internal' })).toEqual({ kind: 'failed', reason: 'server' });
    });
  });

  describe('delete', () => {
    async function remove(status: number, body: unknown) {
      const p = firstValueFrom(service.delete(job().id));
      const r = http.expectOne(scanUrl(job().id));
      expect(r.request.method).toBe('DELETE');
      respond(r, status, body);
      return p;
    }

    it('maps each answer', async () => {
      expect(await remove(204, null)).toEqual({ kind: 'ok' });
      expect(await remove(404, { error: 'not_found' })).toEqual({ kind: 'not-found' });
      expect(await remove(409, { error: 'scan_running' })).toEqual({ kind: 'running' });
      expect(await remove(500, { error: 'internal' })).toEqual({
        kind: 'failed',
        reason: 'server',
      });
      expect(await remove(0, null)).toEqual({ kind: 'failed', reason: 'unreachable' });
    });
  });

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
    it('returns the scans and the succeeded scans', async () => {
      const p = firstValueFrom(service.latest());
      http.expectOne(SCANS_LATEST_URL).flush({ scans: [succeeded], succeeded: [succeeded] });
      expect(await p).toEqual({ kind: 'ok', scans: [succeeded], succeeded: [succeeded] });
    });

    it('treats a body without a valid succeeded list as unreachable', async () => {
      for (const body of [{ scans: [succeeded] }, { scans: [], succeeded: [{ id: 1 }] }]) {
        const p = firstValueFrom(service.latest());
        http.expectOne(SCANS_LATEST_URL).flush(body);
        expect(await p).toEqual({ kind: 'failed', reason: 'unreachable' });
      }
    });

    it('maps failures', async () => {
      const p = firstValueFrom(service.latest());
      http
        .expectOne(SCANS_LATEST_URL)
        .flush({ error: 'internal' }, { status: 500, statusText: 'x' });
      expect(await p).toEqual({ kind: 'failed', reason: 'server' });
    });
  });

  describe('history', () => {
    async function history(status: number, body: unknown, repo = 'nginx') {
      const p = firstValueFrom(service.history(repo));
      const r = http.expectOne(scanHistoryUrl(repo));
      expect(r.request.method).toBe('GET');
      respond(r, status, body);
      return p;
    }

    it('encodes the repository in the query', () => {
      expect(scanHistoryUrl('ghcr.io/a/b')).toBe('/api/scans/history?repo=ghcr.io%2Fa%2Fb');
      expect(scanHistoryUrl('localhost:5000/app')).toBe(
        '/api/scans/history?repo=localhost%3A5000%2Fapp',
      );
    });

    it('returns the repository and scans on 200', async () => {
      const body = { repository: 'ghcr.io/a/b', scans: [job()] };
      expect(await history(200, body, 'ghcr.io/a/b')).toEqual({ kind: 'ok', ...body });
    });

    it('maps 400 invalid_repository to invalid', async () => {
      expect(await history(400, { error: 'invalid_repository' })).toEqual({ kind: 'invalid' });
    });

    it('maps 500 to server and a network error to unreachable', async () => {
      expect(await history(500, { error: 'internal' })).toEqual({
        kind: 'failed',
        reason: 'server',
      });
      expect(await history(0, null)).toEqual({ kind: 'failed', reason: 'unreachable' });
    });

    it('rejects a malformed body', async () => {
      expect(await history(200, { repository: 'nginx', scans: [{ id: 1 }] })).toEqual({
        kind: 'failed',
        reason: 'unreachable',
      });
      expect(await history(200, { scans: [] })).toEqual({ kind: 'failed', reason: 'unreachable' });
    });
  });

  describe('compare', () => {
    async function compare(status: number, body: unknown) {
      const p = firstValueFrom(service.compare(OLDER_ID, NEWER_ID));
      const r = http.expectOne(scanCompareUrl(OLDER_ID, NEWER_ID));
      expect(r.request.method).toBe('GET');
      respond(r, status, body);
      return p;
    }

    it('builds the URL with both ids', () => {
      expect(scanCompareUrl('a', 'b')).toBe('/api/scans/compare?a=a&b=b');
    });

    it('returns the comparison on 200', async () => {
      const body = comparison();
      expect(await compare(200, body)).toEqual({ kind: 'ok', comparison: body });
    });

    it('maps 400, 404 and 409 to their kinds', async () => {
      expect(await compare(400, { error: 'invalid_ids' })).toEqual({ kind: 'invalid' });
      expect(await compare(404, { error: 'not_found' })).toEqual({ kind: 'not-found' });
      expect(await compare(409, { error: 'not_succeeded' })).toEqual({ kind: 'not-succeeded' });
    });

    it('maps 500 to server and a network error to unreachable', async () => {
      expect(await compare(500, { error: 'internal' })).toEqual({
        kind: 'failed',
        reason: 'server',
      });
      expect(await compare(0, null)).toEqual({ kind: 'failed', reason: 'unreachable' });
    });

    it('rejects a malformed body', async () => {
      const bad = comparison();
      expect(await compare(200, { ...bad, older: job() })).toEqual({
        kind: 'failed',
        reason: 'unreachable',
      });
      expect(
        await compare(200, { ...bad, fixed: { counts: bad.fixed.counts, rows: [{ id: 1 }] } }),
      ).toEqual({ kind: 'failed', reason: 'unreachable' });
      expect(
        await compare(200, {
          ...bad,
          still: {
            counts: bad.still.counts,
            rows: [{ ...bad.still.rows[0], newerVersions: null }],
          },
        }),
      ).toEqual({ kind: 'failed', reason: 'unreachable' });
      expect(await compare(200, '<html>')).toEqual({ kind: 'failed', reason: 'unreachable' });
    });
  });

  describe('get', () => {
    const id = '0190a000-0000-7000-8000-000000000001';

    async function get(status: number, body: unknown) {
      const p = firstValueFrom(service.get(id));
      const r = http.expectOne(scanUrl(id));
      expect(r.request.method).toBe('GET');
      respond(r, status, body);
      return p;
    }

    it('returns the scan and findings on 200', async () => {
      const body = { scan: detail(), findings: [finding()] };
      expect(await get(200, body)).toEqual({ kind: 'ok', ...body });
    });

    it('maps 404 not_found to not-found', async () => {
      expect(await get(404, { error: 'not_found' })).toEqual({ kind: 'not-found' });
    });

    it('maps 500 to server and a network error to unreachable', async () => {
      expect(await get(500, { error: 'internal' })).toEqual({ kind: 'failed', reason: 'server' });
      expect(await get(0, null)).toEqual({ kind: 'failed', reason: 'unreachable' });
    });

    it('rejects a malformed body', async () => {
      expect(await get(200, { scan: job(), findings: [] })).toEqual({
        kind: 'failed',
        reason: 'unreachable',
      });
      expect(await get(200, { scan: detail(), findings: null })).toEqual({
        kind: 'failed',
        reason: 'unreachable',
      });
      expect(await get(200, '<html>')).toEqual({ kind: 'failed', reason: 'unreachable' });
    });
  });
});

describe('isFinding', () => {
  it('accepts a finding', () => {
    expect(isFinding(finding())).toBe(true);
  });

  it('rejects an unknown severity and a missing targets', () => {
    expect(isFinding({ ...finding(), severity: 'SEVERE' })).toBe(false);
    const { targets: _, ...noTargets } = finding();
    expect(isFinding(noTargets)).toBe(false);
    expect(isFinding({ ...finding(), targets: [1] })).toBe(false);
  });
});
