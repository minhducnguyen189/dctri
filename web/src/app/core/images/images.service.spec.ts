import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { IMAGES_URL, ImageDetail, ImageSummary } from './images.model';
import { ImagesService } from './images.service';

describe('ImagesService', () => {
  let service: ImagesService;
  let http: HttpTestingController;
  const nginx: ImageSummary = {
    id: 'sha256:a8758716bb6aa4d90071160d27028fe4eaee7ce8166221a97d30440c8eac2be6',
    tags: [
      { repository: 'nginx', tag: '1.25.3' },
      { repository: 'nginx', tag: 'latest' },
    ],
    size: 187_000_000,
    created: '2024-02-14T10:21:07Z',
    containers: 2,
  };
  const dangling: ImageSummary = {
    id: 'sha256:0b1f',
    tags: [],
    size: 5,
    created: null,
    containers: 0,
  };

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(ImagesService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  async function list(status: number, body: string | object | null) {
    const p = firstValueFrom(service.list());
    const r = http.expectOne(IMAGES_URL);
    expect(r.request.method).toBe('GET');
    if (status === 0) r.error(new ProgressEvent('error'));
    else if (status === 200) r.flush(body);
    else r.flush(body, { status, statusText: 'x' });
    return p;
  }

  it('returns the images', async () => {
    expect(await list(200, { images: [nginx, dangling] })).toEqual({
      kind: 'ok',
      images: [nginx, dangling],
    });
  });

  it('returns an empty list', async () => {
    expect(await list(200, { images: [] })).toEqual({ kind: 'ok', images: [] });
  });

  it('treats a body of the wrong shape as unreachable', async () => {
    expect(await list(200, { images: [{ id: 'x' }] })).toEqual({
      kind: 'failed',
      reason: 'unreachable',
    });
    expect(await list(200, { images: [{ ...nginx, tags: [{ repository: 'a' }] }] })).toEqual({
      kind: 'failed',
      reason: 'unreachable',
    });
  });

  it('maps 503 runtime_unavailable to runtime-down', async () => {
    expect(await list(503, { error: 'runtime_unavailable' })).toEqual({ kind: 'runtime-down' });
  });

  it('maps other API errors to server', async () => {
    expect(await list(500, { error: 'internal' })).toEqual({ kind: 'failed', reason: 'server' });
  });

  it('maps a network failure or a non-API error page to unreachable', async () => {
    expect(await list(0, null)).toEqual({ kind: 'failed', reason: 'unreachable' });
    expect(await list(502, '<html>Bad gateway</html>')).toEqual({
      kind: 'failed',
      reason: 'unreachable',
    });
  });

  describe('get', () => {
    const hex = 'a8758716bb6aa4d90071160d27028fe4eaee7ce8166221a97d30440c8eac2be6';
    const detail: ImageDetail = {
      id: `sha256:${hex}`,
      tags: [{ repository: 'nginx', tag: '1.25.3' }],
      size: 187_000_000,
      created: '2026-11-28T10:00:00Z',
      containers: [{ id: 'c1', name: 'web', state: 'running' }],
    };

    async function get(status: number, body: string | object | null) {
      const p = firstValueFrom(service.get(hex));
      const r = http.expectOne(`${IMAGES_URL}/${hex}`);
      expect(r.request.method).toBe('GET');
      if (status === 0) r.error(new ProgressEvent('error'));
      else if (status === 200) r.flush(body);
      else r.flush(body, { status, statusText: 'x' });
      return p;
    }

    it('returns the image', async () => {
      expect(await get(200, { image: detail })).toEqual({ kind: 'ok', image: detail });
      const bare = { ...detail, tags: [], created: null, containers: [] };
      expect(await get(200, { image: bare })).toEqual({ kind: 'ok', image: bare });
    });

    it('maps 404 not_found and 400 invalid_id to not-found', async () => {
      expect(await get(404, { error: 'not_found' })).toEqual({ kind: 'not-found' });
      expect(await get(400, { error: 'invalid_id' })).toEqual({ kind: 'not-found' });
    });

    it('maps 503 runtime_unavailable to runtime-down', async () => {
      expect(await get(503, { error: 'runtime_unavailable' })).toEqual({ kind: 'runtime-down' });
    });

    it('maps other failures like list does', async () => {
      expect(await get(500, { error: 'internal' })).toEqual({ kind: 'failed', reason: 'server' });
      expect(await get(0, null)).toEqual({ kind: 'failed', reason: 'unreachable' });
      expect(await get(404, '<html>')).toEqual({ kind: 'failed', reason: 'unreachable' });
      expect(await get(200, { image: { ...detail, containers: [{ id: 'c1' }] } })).toEqual({
        kind: 'failed',
        reason: 'unreachable',
      });
    });
  });
});
