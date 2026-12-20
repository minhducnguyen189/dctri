import { RegistryError } from '../core/registry/registry.model';
import { canRetry, fetchErrorReason, versionLines } from './upgrade-messages';

const err = (e: Partial<RegistryError>): RegistryError => ({
  code: 'bad_response',
  registry: 'Docker Hub',
  repository: 'nginx',
  host: '',
  retryAfter: 0,
  ...e,
});

const text = (e: RegistryError) => {
  const r = fetchErrorReason(e);
  return r.lead + (r.code ? `[${r.code}]` : '') + r.rest;
};

describe('fetchErrorReason', () => {
  it('words every code as the copy table says', () => {
    expect(text(err({ code: 'rate_limited', retryAfter: 240 }))).toBe(
      'Docker Hub rate limit reached (429 Too Many Requests). Try again in 4 min.',
    );
    expect(text(err({ code: 'rate_limited' }))).toBe(
      'Docker Hub rate limit reached (429 Too Many Requests).',
    );
    expect(text(err({ code: 'not_found', repository: 'acme/api' }))).toBe(
      '[acme/api] wasn’t found on Docker Hub. It may be private or built locally.',
    );
    expect(
      text(err({ code: 'unauthorized', registry: 'ghcr.io', repository: 'ghcr.io/o/n' })),
    ).toBe(
      'ghcr.io wouldn’t list the tags of [ghcr.io/o/n] without signing in. It may be private or built locally.',
    );
    expect(
      text(
        err({
          code: 'unsupported_registry',
          registry: '',
          repository: '',
          host: 'registry.example.com',
        }),
      ),
    ).toBe(
      '[registry.example.com] isn’t supported. dctri reads tags from Docker Hub, ghcr.io and quay.io.',
    );
    expect(text(err({ code: 'unreachable', registry: 'quay.io' }))).toBe(
      'couldn’t reach quay.io. Check that the dctri container can make outbound HTTPS connections.',
    );
    expect(text(err({ code: 'bad_response' }))).toBe(
      'Docker Hub sent a response dctri couldn’t read.',
    );
  });

  it('rounds the wait up to whole minutes, at least one', () => {
    expect(text(err({ code: 'rate_limited', retryAfter: 1 }))).toContain('Try again in 1 min.');
    expect(text(err({ code: 'rate_limited', retryAfter: 61 }))).toContain('Try again in 2 min.');
  });

  it('offers Try again except for an unsupported registry', () => {
    expect(canRetry(err({ code: 'rate_limited' }))).toBe(true);
    expect(canRetry(err({ code: 'unsupported_registry' }))).toBe(false);
  });
});

describe('versionLines', () => {
  it('names the lines of three-part, two-part, one-part and prefixed versions', () => {
    expect(versionLines('1.25.3')).toEqual({
      parts: 3,
      sameMinor: '1.25.x',
      sameMajor: '1.x',
      newerMajor: '2.x and up',
    });
    expect(versionLines('15.4-alpine')).toMatchObject({
      parts: 2,
      sameMajor: '15.x',
      newerMajor: '16 and up',
    });
    expect(versionLines('15')).toMatchObject({ parts: 1, newerMajor: '16 and up' });
    expect(versionLines('v2.1.0')).toMatchObject({
      sameMinor: 'v2.1.x',
      newerMajor: 'v3.x and up',
    });
    expect(versionLines('latest')).toBeNull();
  });
});
