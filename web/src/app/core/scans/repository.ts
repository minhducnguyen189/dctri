/**
 * An image reference split into repository and tag, as the backend's
 * scan.Repository does (story 014): the tag separator is the last ':' after
 * the last '/', so "localhost:5000/app:1.0" is repository
 * "localhost:5000/app", tag "1.0".
 */
function tagColon(ref: string): number {
  const i = ref.lastIndexOf(':');
  return i > ref.lastIndexOf('/') ? i : -1;
}

/** "nginx:1.27" → "nginx"; "" → "". */
export function repositoryOf(ref: string): string {
  const i = tagColon(ref);
  return i < 0 ? ref : ref.slice(0, i);
}

/** "nginx:1.27" → "1.27"; a ref without a tag, or "", → "". */
export function tagOf(ref: string): string {
  const i = tagColon(ref);
  return i < 0 ? '' : ref.slice(i + 1);
}
