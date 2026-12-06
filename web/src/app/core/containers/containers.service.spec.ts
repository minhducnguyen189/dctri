import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { CONTAINERS_URL, ContainerRow } from './containers.model';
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
});
