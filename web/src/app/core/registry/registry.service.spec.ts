import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { NGINX_TAGS } from './registry.fixtures';
import { TAG_PATTERN, registryTagsUrl } from './registry.model';
import { RegistryService } from './registry.service';

describe('RegistryService', () => {
  let service: RegistryService;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(RegistryService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  async function tags(status: number, body: string | object | null, refresh = false) {
    const p = firstValueFrom(service.tags('nginx:1.25.3', refresh));
    const r = http.expectOne(registryTagsUrl('nginx:1.25.3', refresh));
    expect(r.request.method).toBe('GET');
    if (status === 0) r.error(new ProgressEvent('error'));
    else if (status === 200) r.flush(body);
    else r.flush(body, { status, statusText: 'x' });
    return p;
  }

  it('builds the URL, encoding the ref', () => {
    expect(registryTagsUrl('ghcr.io/o/n:v1+x', false)).toBe(
      '/api/registry/tags?ref=ghcr.io%2Fo%2Fn%3Av1%2Bx',
    );
    expect(registryTagsUrl('nginx:1', true)).toBe('/api/registry/tags?ref=nginx%3A1&refresh=1');
  });

  it('returns the tag list', async () => {
    expect(await tags(200, NGINX_TAGS)).toEqual({ kind: 'ok', list: NGINX_TAGS });
  });

  it('asks for a refresh', async () => {
    expect(await tags(200, NGINX_TAGS, true)).toEqual({ kind: 'ok', list: NGINX_TAGS });
  });

  it('maps a malformed body to unreachable', async () => {
    expect(await tags(200, { ...NGINX_TAGS, other: null })).toEqual({
      kind: 'failed',
      reason: 'unreachable',
    });
  });

  for (const code of [
    'rate_limited',
    'not_found',
    'unauthorized',
    'unreachable',
    'bad_response',
  ] as const) {
    it(`maps 502 ${code} to a registry error`, async () => {
      const body = {
        error: 'registry',
        code,
        registry: 'Docker Hub',
        repository: 'nginx',
        host: '',
        retryAfter: code === 'rate_limited' ? 240 : 0,
      };
      expect(await tags(502, body)).toEqual({
        kind: 'registry-error',
        error: {
          code,
          registry: 'Docker Hub',
          repository: 'nginx',
          host: '',
          retryAfter: body.retryAfter,
        },
      });
    });
  }

  it('maps 422 unsupported_registry', async () => {
    const body = {
      error: 'registry',
      code: 'unsupported_registry',
      registry: '',
      repository: '',
      host: 'registry.example.com',
      retryAfter: 0,
    };
    expect(await tags(422, body)).toEqual({
      kind: 'registry-error',
      error: {
        code: 'unsupported_registry',
        registry: '',
        repository: '',
        host: 'registry.example.com',
        retryAfter: 0,
      },
    });
  });

  it('maps an unknown registry code to a server failure', async () => {
    const body = {
      error: 'registry',
      code: 'nope',
      registry: '',
      repository: '',
      host: '',
      retryAfter: 0,
    };
    expect(await tags(502, body)).toEqual({ kind: 'failed', reason: 'server' });
  });

  it('maps 400 invalid_ref', async () => {
    expect(await tags(400, { error: 'invalid_ref' })).toEqual({ kind: 'invalid-ref' });
  });

  it('maps 500 to server and no response to unreachable', async () => {
    expect(await tags(500, { error: 'internal' })).toEqual({ kind: 'failed', reason: 'server' });
    expect(await tags(502, 'Bad Gateway')).toEqual({ kind: 'failed', reason: 'unreachable' });
    expect(await tags(0, null)).toEqual({ kind: 'failed', reason: 'unreachable' });
  });

  it('accepts OCI tags only', () => {
    for (const t of ['1.27.3', '1.27-alpine', 'latest', '_x', 'A'.repeat(128)]) {
      expect(TAG_PATTERN.test(t)).toBe(true);
    }
    for (const t of ['', '1.4 beta', '-x', '.x', 'a:b', 'A'.repeat(129)]) {
      expect(TAG_PATTERN.test(t)).toBe(false);
    }
  });
});
