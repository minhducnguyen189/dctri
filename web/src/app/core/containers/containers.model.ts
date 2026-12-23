/**
 * GET /api/containers (internal/httpapi/containers.go); the actions are
 * POST {url}/{id}/start|stop|restart and DELETE {url}/{id}
 * (internal/httpapi/container_actions.go).
 */
export const CONTAINERS_URL = '/api/containers';

/** Every state the engine reports. */
export type ContainerState =
  'created' | 'running' | 'paused' | 'restarting' | 'removing' | 'exited' | 'dead';

export const CONTAINER_STATES: readonly ContainerState[] = [
  'created',
  'running',
  'paused',
  'restarting',
  'removing',
  'exited',
  'dead',
];

/** A container on the host, as GET /api/containers returns it. */
export interface ContainerRow {
  id: string;
  name: string;
  image: string; // display reference, e.g. "nginx:1.25.3", or a short ID
  imageId: string; // full "sha256:…"
  imageExists: boolean; // the image is on the host: link to its page
  state: ContainerState;
  status: string; // engine text, e.g. "Up 3 days"
  ports: string[]; // published ports, e.g. "0.0.0.0:80→80"
  composeProject: string; // '' when not part of a compose project
  created: string | null; // RFC 3339; null when the engine didn't say
  self: boolean; // dctri's own container: no actions
}

export type ListContainersResult =
  | { kind: 'ok'; containers: ContainerRow[] }
  /** 503 runtime_unavailable; runtimeInterceptor has already marked the runtime down. */
  | { kind: 'runtime-down' }
  | { kind: 'failed'; reason: 'server' | 'unreachable' };

export function isContainerState(v: unknown): v is ContainerState {
  return typeof v === 'string' && (CONTAINER_STATES as readonly string[]).includes(v);
}

/** What a user can do to a container (story 019). */
export type ContainerAction = 'start' | 'stop' | 'restart' | 'remove';

export type ContainerActionResult =
  | { kind: 'ok' }
  /** 404 container_not_found: gone since the list loaded. */
  | { kind: 'not-found' }
  /** 409 self_container: dctri's own container. */
  | { kind: 'self' }
  /** 409 container_running: remove of a live container. */
  | { kind: 'running' }
  /** 409 upgrade_in_progress: part of a running upgrade (story 021). */
  | { kind: 'upgrading' }
  /** 422 runtime_error: the engine refused or failed; message is its own text. */
  | { kind: 'runtime-error'; message: string }
  /** 503 runtime_unavailable; runtimeInterceptor has already marked the runtime down. */
  | { kind: 'runtime-down' }
  | { kind: 'failed'; reason: 'server' | 'unreachable' };
