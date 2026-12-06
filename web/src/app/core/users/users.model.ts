/** A row of GET /api/users (admin only). */
export interface UserRow {
  /** UUIDv7. */
  id: string;
  username: string;
  isAdmin: boolean;
  mustChangePassword: boolean;
  /** RFC 3339, UTC. */
  createdAt: string;
}

/** POST /api/users request. */
export interface CreateUserRequest {
  username: string;
  password: string;
  passwordConfirm: string;
}

export type CreateUserFieldErrors = Partial<Record<keyof CreateUserRequest, string>>;

export type ListUsersResult =
  { kind: 'ok'; users: UserRow[] } | { kind: 'failed'; reason: 'unreachable' | 'server' };

export type CreateUserResult =
  | { kind: 'ok'; user: UserRow } // 201
  | { kind: 'field-errors'; fields: CreateUserFieldErrors } // 400 validation, 409 username_taken
  | { kind: 'server-error' } // 5xx, 403, 413, 415, 400 bad_request
  | { kind: 'unreachable' }; // network error or non-JSON response

export type DeleteUserResult =
  | { kind: 'ok' } // 204
  | { kind: 'not-found' } // 404 not_found (already deleted)
  | { kind: 'self' } // 409 cannot_delete_self
  | { kind: 'server-error' } // 5xx, 403, other API errors
  | { kind: 'unreachable' }; // network error or non-JSON error body
