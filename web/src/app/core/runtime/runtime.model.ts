/** GET /api/runtime (internal/httpapi/runtime.go). */
export const RUNTIME_URL = '/api/runtime';

/** README section that explains which socket to mount. */
export const SETUP_DOCS_URL = 'https://github.com/minhducnguyen189/dctri#container-runtime-socket';

/** While the runtime is down, check again this often. */
export const RUNTIME_RETRY_MS = 10_000;

export type RuntimeKind = 'docker' | 'podman';

/** GET /api/runtime 200 body. */
export interface RuntimeInfo {
  runtime: RuntimeKind;
  version: string;
}

/** What the browser knows about the container runtime. */
export type RuntimeState =
  | { kind: 'unknown' } // first check not answered yet
  | { kind: 'up'; info: RuntimeInfo }
  | { kind: 'down' }; // 503 runtime_unavailable

const NAMES: Record<RuntimeKind, string> = { docker: 'Docker', podman: 'Podman' };

/** "docker" + "27.3.1" → "Docker 27.3.1" */
export function runtimeLabel(info: RuntimeInfo): string {
  const name = NAMES[info.runtime] ?? info.runtime;
  return info.version ? `${name} ${info.version}` : name;
}

/** True for the error body every runtime-backed endpoint sends when the engine is unreachable. */
export function isRuntimeUnavailable(status: number, body: unknown): boolean {
  return status === 503 && (body as { error?: unknown } | null)?.error === 'runtime_unavailable';
}
