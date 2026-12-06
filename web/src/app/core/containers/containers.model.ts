/** GET /api/containers (internal/httpapi/containers.go). */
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
}

export type ListContainersResult =
  | { kind: 'ok'; containers: ContainerRow[] }
  /** 503 runtime_unavailable; runtimeInterceptor has already marked the runtime down. */
  | { kind: 'runtime-down' }
  | { kind: 'failed'; reason: 'server' | 'unreachable' };

export function isContainerState(v: unknown): v is ContainerState {
  return typeof v === 'string' && (CONTAINER_STATES as readonly string[]).includes(v);
}
