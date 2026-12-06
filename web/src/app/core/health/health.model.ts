/** GET /api/health response body (internal/httpapi/health.go). */
export interface Health {
  status: 'ok' | 'error';
  version: string;
  db: 'ok' | 'error';
  runtime: 'docker' | 'podman' | 'unavailable';
  runtimeVersion: string; // "" when unavailable
}

/** What the status page shows, derived from one health call. */
export type HealthCheck =
  | { kind: 'ok'; health: Health } // db ok, runtime docker or podman
  | { kind: 'runtime-unavailable'; health: Health } // db ok, runtime unavailable
  | { kind: 'db-error'; health: Health } // HTTP 503 with a health body
  | { kind: 'server-unreachable' }; // network error, non-JSON, or any other status
