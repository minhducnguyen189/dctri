import { RegistryError } from '../core/registry/registry.model';

/**
 * The reason after "Could not fetch tags: " (story 016 AC 4), in three parts
 * so the repository or host can be set in <code>: lead + code + rest.
 */
export interface FetchErrorReason {
  lead: string;
  code: string; // '' = none
  rest: string;
}

/** The reason text for a registry error, per the design's copy table. */
export function fetchErrorReason(e: RegistryError): FetchErrorReason {
  const reg = e.registry;
  switch (e.code) {
    case 'rate_limited': {
      const wait =
        e.retryAfter > 0 ? ` Try again in ${Math.max(1, Math.ceil(e.retryAfter / 60))} min.` : '';
      return {
        lead: `${reg} rate limit reached (429 Too Many Requests).${wait}`,
        code: '',
        rest: '',
      };
    }
    case 'not_found':
      return {
        lead: '',
        code: e.repository,
        rest: ` wasn’t found on ${reg}. It may be private or built locally.`,
      };
    case 'unauthorized':
      // Docker Hub answers 401, not 404, for a repository that doesn't exist,
      // so this also covers locally built images.
      return {
        lead: `${reg} wouldn’t list the tags of `,
        code: e.repository,
        rest: ' without signing in. It may be private or built locally.',
      };
    case 'unsupported_registry':
      return {
        lead: '',
        code: e.host,
        rest: ' isn’t supported. dctri reads tags from Docker Hub, ghcr.io and quay.io.',
      };
    case 'unreachable':
      return {
        lead: `couldn’t reach ${reg}. Check that the dctri container can make outbound HTTPS connections.`,
        code: '',
        rest: '',
      };
    case 'bad_response':
      return { lead: `${reg} sent a response dctri couldn’t read.`, code: '', rest: '' };
  }
}

/** Whether Try again can help: not for a registry dctri doesn't support. */
export function canRetry(e: RegistryError): boolean {
  return e.code !== 'unsupported_registry';
}

/** Group subtitles for a version tag such as "1.25.3", "v2.1" or "15.4-alpine". */
export interface VersionLines {
  parts: number; // 1–4
  sameMinor: string; // "1.25.x"
  sameMajor: string; // "1.x"
  newerMajor: string; // "2.x and up", or "16 and up" for one- and two-part versions
}

export function versionLines(current: string): VersionLines | null {
  const m = /^(v?)(\d+(?:\.\d+){0,3})(?:-|$)/.exec(current);
  if (!m) return null;
  const v = m[1];
  const nums = m[2].split('.').map(Number);
  const [major, minor] = nums;
  return {
    parts: nums.length,
    sameMinor: `${v}${major}.${minor}.x`,
    sameMajor: `${v}${major}.x`,
    newerMajor: nums.length >= 3 ? `${v}${major + 1}.x and up` : `${v}${major + 1} and up`,
  };
}
