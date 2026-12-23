import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { CONTAINERS_URL, ContainerAction, ContainerRow } from './containers.model';
import { ContainersService } from './containers.service';

describe('ContainersService', () => {
  let service: ContainersService;
  let http: HttpTestingController;
  const web: ContainerRow = {
    id: 'c1',
    name: 'web',
    image: 'nginx:1.25.3',
    imageId: 'sha256:a875',
    imageExists: true,
    state: 'running',
    status: 'Up 3 days',
    ports: ['0.0.0.0:80→80'],
    composeProject: 'blog',
    created: '2026-12-03T09:00:00Z',
    self: false,
  };

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(ContainersService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  async function list(status: number, body: string | object | null) {
    const p = firstValueFrom(service.list());
    const r = http.expectOne(CONTAINERS_URL);
    expect(r.request.method).toBe('GET');
    if (status === 0) r.error(new ProgressEvent('error'));
    else if (status === 200) r.flush(body);
    else r.flush(body, { status, statusText: 'x' });
    return p;
  }

  it('returns the containers', async () => {
    const stopped = { ...web, id: 'c2', state: 'exited', created: null, ports: [] };
    expect(await list(200, { containers: [web, stopped] })).toEqual({
      kind: 'ok',
      containers: [web, stopped],
    });
  });

  it('returns an empty list', async () => {
    expect(await list(200, { containers: [] })).toEqual({ kind: 'ok', containers: [] });
  });

  it('requires the self flag', async () => {
    const { self: _self, ...noSelf } = web;
    expect(await list(200, { containers: [noSelf] })).toEqual({
      kind: 'failed',
      reason: 'unreachable',
    });
  });

  it('treats a malformed body as unreachable', async () => {
    expect(await list(200, { containers: [{ ...web, state: 'weird' }] })).toEqual({
      kind: 'failed',
      reason: 'unreachable',
    });
    expect(await list(200, '<html>')).toEqual({ kind: 'failed', reason: 'unreachable' });
  });

  it('maps a network error to unreachable', async () => {
    expect(await list(0, null)).toEqual({ kind: 'failed', reason: 'unreachable' });
  });

  it('maps a JSON 500 to server', async () => {
    expect(await list(500, { error: 'internal' })).toEqual({ kind: 'failed', reason: 'server' });
  });

  it('maps 503 runtime_unavailable to runtime-down', async () => {
    expect(await list(503, { error: 'runtime_unavailable' })).toEqual({ kind: 'runtime-down' });
  });
  describe('act', () => {
    const ID = 'a'.repeat(64);

    async function act(
      action: ContainerAction,
      status: number,
      body: string | object | null = null,
    ) {
      const p = firstValueFrom(service.act(ID, action));
      const url =
        action === 'remove' ? `${CONTAINERS_URL}/${ID}` : `${CONTAINERS_URL}/${ID}/${action}`;
      const r = http.expectOne(url);
      expect(r.request.method).toBe(action === 'remove' ? 'DELETE' : 'POST');
      if (status === 0) r.error(new ProgressEvent('error'));
      else if (status === 204) r.flush(null, { status: 204, statusText: 'No Content' });
      else r.flush(body, { status, statusText: 'x' });
      return p;
    }

    it('sends each action to its route and maps 204 to ok', async () => {
      for (const a of ['start', 'stop', 'restart', 'remove'] as const) {
        expect(await act(a, 204)).toEqual({ kind: 'ok' });
      }
    });

    it('maps the documented errors', async () => {
      expect(await act('stop', 404, { error: 'container_not_found' })).toEqual({
        kind: 'not-found',
      });
      expect(await act('stop', 409, { error: 'self_container' })).toEqual({ kind: 'self' });
      expect(await act('stop', 409, { error: 'upgrade_in_progress' })).toEqual({
        kind: 'upgrading',
      });
      expect(await act('remove', 409, { error: 'container_running' })).toEqual({
        kind: 'running',
      });
      expect(
        await act('start', 422, { error: 'runtime_error', message: 'port is already allocated' }),
      ).toEqual({ kind: 'runtime-error', message: 'port is already allocated' });
      expect(await act('start', 503, { error: 'runtime_unavailable' })).toEqual({
        kind: 'runtime-down',
      });
      expect(await act('start', 500, { error: 'internal' })).toEqual({
        kind: 'failed',
        reason: 'server',
      });
      expect(await act('start', 0)).toEqual({ kind: 'failed', reason: 'unreachable' });
      expect(await act('start', 502, '<html>')).toEqual({ kind: 'failed', reason: 'unreachable' });
    });
  });
});
