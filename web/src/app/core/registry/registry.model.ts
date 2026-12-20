/** GET /api/registry/tags (internal/httpapi/registry.go, story 016). */
export const REGISTRY_TAGS_URL = '/api/registry/tags';

/** The tags URL for an image reference such as "nginx:1.25.3"; refresh skips the server's 1-hour cache. */
export function registryTagsUrl(ref: string, refresh: boolean): string {
  const q = `ref=${encodeURIComponent(ref)}`;
  return `${REGISTRY_TAGS_URL}?${q}${refresh ? '&refresh=1' : ''}`;
}

/** GET /api/registry/tags 200 body: a repository's tags, grouped against the current tag. */
export interface TagList {
  ref: string; // as requested
  repository: string; // "docker.io/library/nginx"
  registry: string; // "Docker Hub", "ghcr.io", "quay.io"
  current: string; // "1.25.3"
  versioned: boolean; // current is a version number
  fetchedAt: string; // RFC 3339
  cached: boolean;
  truncated: boolean;
  sameMinor: string[]; // newest first
  sameMajor: string[];
  newerMajor: string[];
  versions: string[]; // only when !versioned: the highest version tags
  other: string[]; // not version numbers; "latest" first
}

export type RegistryErrorCode =
  | 'rate_limited'
  | 'not_found'
  | 'unauthorized'
  | 'unsupported_registry'
  | 'unreachable'
  | 'bad_response';

const REGISTRY_ERROR_CODES: readonly string[] = [
  'rate_limited',
  'not_found',
  'unauthorized',
  'unsupported_registry',
  'unreachable',
  'bad_response',
] satisfies RegistryErrorCode[];

/** The 502/422 body of a registry failure, without its "error": "registry". */
export interface RegistryError {
  code: RegistryErrorCode;
  registry: string; // label; "" for unsupported_registry
  repository: string; // short form: "nginx", "acme/api", "ghcr.io/o/n"; "" for unsupported_registry
  host: string; // only for unsupported_registry
  retryAfter: number; // seconds; 0 if unknown
}

export type TagListResult =
  | { kind: 'ok'; list: TagList }
  | { kind: 'registry-error'; error: RegistryError }
  /** 400 invalid_ref: the reference has no tag (the page only sends tagged refs). */
  | { kind: 'invalid-ref' }
  | { kind: 'failed'; reason: 'server' | 'unreachable' };

/** OCI tag grammar, for the manual tag field. */
export const TAG_PATTERN = /^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$/;

const isStrings = (v: unknown): v is string[] =>
  Array.isArray(v) && v.every((s) => typeof s === 'string');

export function isTagList(v: unknown): v is TagList {
  if (typeof v !== 'object' || v === null) return false;
  const r = v as Record<string, unknown>;
  return (
    ['ref', 'repository', 'registry', 'current', 'fetchedAt'].every(
      (k) => typeof r[k] === 'string',
    ) &&
    ['versioned', 'cached', 'truncated'].every((k) => typeof r[k] === 'boolean') &&
    ['sameMinor', 'sameMajor', 'newerMajor', 'versions', 'other'].every((k) => isStrings(r[k]))
  );
}

/** A registry error body; an unknown code is not one, so it falls back to a generic failure. */
export function isRegistryError(v: unknown): v is RegistryError & { error: 'registry' } {
  if (typeof v !== 'object' || v === null) return false;
  const r = v as Record<string, unknown>;
  return (
    r['error'] === 'registry' &&
    typeof r['code'] === 'string' &&
    REGISTRY_ERROR_CODES.includes(r['code']) &&
    typeof r['registry'] === 'string' &&
    typeof r['repository'] === 'string' &&
    typeof r['host'] === 'string' &&
    typeof r['retryAfter'] === 'number'
  );
}
