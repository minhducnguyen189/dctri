/** The signed-in account (GET /api/session, POST /api/login). */
export interface User {
  /** UUIDv7. */
  id: string;
  username: string;
  isAdmin: boolean;
  /** Set on accounts the admin created, until they choose their own password. */
  mustChangePassword: boolean;
}

/** POST /api/login request. */
export interface LoginRequest {
  username: string;
  password: string;
}

export type LoginFieldErrors = Partial<Record<keyof LoginRequest, string>>;

export type LoginResult =
  | { kind: 'ok'; user: User }
  | { kind: 'invalid' } // 401 invalid_credentials
  | { kind: 'locked'; retryAfterSec: number } // 429
  | { kind: 'field-errors'; fields: LoginFieldErrors } // 400 validation
  | { kind: 'server-error' } // 5xx, 403, 413, 415, 400 bad_request
  | { kind: 'unreachable' }; // network error or non-JSON response

export type LogoutResult = { kind: 'ok' } | { kind: 'failed'; reason: 'unreachable' | 'server' };
