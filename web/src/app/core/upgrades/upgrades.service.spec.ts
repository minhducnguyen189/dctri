import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { Observable, firstValueFrom } from 'rxjs';

import { OLD_CTR, UPGRADE_ID, upgrade, upgradeSource, withLog } from './upgrades.fixtures';
import { UpgradesService } from './upgrades.service';

describe('UpgradesService', () => {
  let service: UpgradesService;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(UpgradesService);
    http = TestBed.inject(HttpTestingController);
  });
  afterEach(() => http.verify());

  async function call<T>(o: Observable<T>, url: string, status: number, body: unknown) {
    const p = firstValueFrom(o);
    const r = http.expectOne(url);
    if (status === 0) r.error(new ProgressEvent('error'));
    else r.flush(body as object, { status, statusText: 'x' });
    return { result: await p, request: r.request };
  }
  const optionsUrl = `/api/containers/${OLD_CTR}/upgrade-options`;
  const options = async (status: number, body: unknown) =>
    (await call(service.options(OLD_CTR), optionsUrl, status, body)).result;
  const start = async (status: number, body: unknown) =>
    call(
      service.start(OLD_CTR, 'nginx:1.27.3', 'sha256:x'),
      `/api/containers/${OLD_CTR}/upgrade`,
      status,
      body,
    );

  it('reads the options', async () => {
    const source = upgradeSource();
    expect(await options(200, source)).toEqual({ kind: 'ok', source });
    const blocked = upgradeSource({ blocked: { code: 'swarm', detail: '' }, options: [] });
    expect(await options(200, blocked)).toEqual({ kind: 'ok', source: blocked });
  });

  it('maps every refusal', async () => {
    const problem = (p: object) => ({ kind: 'problem', problem: p });
    expect(await options(404, { error: 'container_not_found' })).toEqual({ kind: 'gone' });
    expect(await options(503, { error: 'runtime_unavailable' })).toEqual({ kind: 'runtime-down' });
    expect(await options(409, { error: 'container_not_running' })).toEqual(
      problem({ kind: 'not-running' }),
    );
    expect(await options(409, { error: 'upgrade_in_progress' })).toEqual(problem({ kind: 'busy' }));
    expect(await options(409, { error: 'self_container' })).toEqual(problem({ kind: 'self' }));
    expect(await options(422, { error: 'runtime_error', message: 'no' })).toEqual(
      problem({ kind: 'runtime-error', message: 'no' }),
    );
    expect(await options(500, { error: 'internal' })).toEqual(problem({ kind: 'server' }));
    for (const [status, body] of [
      [0, null],
      [502, '<html>'],
      [200, { options: 1 }],
    ] as const) {
      expect(await options(status, body)).toEqual(problem({ kind: 'unreachable' }));
    }
  });

  it('starts an upgrade', async () => {
    const { result, request } = await start(202, upgrade());
    expect(request.method).toBe('POST');
    expect(request.body).toEqual({ ref: 'nginx:1.27.3', imageId: 'sha256:x' });
    expect(result).toEqual({ kind: 'ok', upgrade: upgrade() });
  });

  it('maps a refused start', async () => {
    const blocked = { error: 'upgrade_blocked', code: 'old_exists', detail: 'web-dctri-old' };
    expect((await start(409, blocked)).result).toEqual({
      kind: 'blocked',
      block: { code: 'old_exists', detail: 'web-dctri-old' },
    });
    expect((await start(409, { error: 'image_changed' })).result).toEqual({
      kind: 'problem',
      problem: { kind: 'image-changed' },
    });
    expect((await start(400, { error: 'invalid_request', field: 'ref' })).result).toEqual({
      kind: 'problem',
      problem: { kind: 'server' },
    });
  });

  it('lists upgrades, keeping a deleted user as null', async () => {
    const list = [upgrade({ triggeredBy: null })];
    const { result } = await call(service.list(), '/api/upgrades', 200, { upgrades: list });
    expect(result).toEqual({ kind: 'ok', upgrades: list });
    for (const [status, body] of [
      [500, { error: 'internal' }],
      [200, { upgrades: [{ id: 1 }] }],
      [200, null],
    ] as const) {
      expect((await call(service.list(), '/api/upgrades', status, body)).result).toEqual({
        kind: 'failed',
      });
    }
  });

  it('gets one upgrade with its log', async () => {
    const url = `/api/upgrades/${UPGRADE_ID}`;
    const u = withLog(upgrade());
    expect((await call(service.get(UPGRADE_ID), url, 200, u)).result).toEqual({
      kind: 'ok',
      upgrade: u,
    });
    expect((await call(service.get(UPGRADE_ID), url, 200, upgrade())).result.kind).toBe('failed');
    expect(
      (await call(service.get(UPGRADE_ID), url, 404, { error: 'not_found' })).result.kind,
    ).toBe('failed');
  });
});
