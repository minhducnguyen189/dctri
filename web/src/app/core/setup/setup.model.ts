/** GET /api/setup response. */
export interface SetupStatus {
  required: boolean;
}

/** POST /api/setup request. */
export interface SetupRequest {
  username: string;
  password: string;
  passwordConfirm: string;
}

/** Server field name → message (same text the form shows). */
export type FieldErrors = Partial<Record<keyof SetupRequest, string>>;

export type SetupResult =
  | { kind: 'created' }
  | { kind: 'already-set-up' } // 409
  | { kind: 'invalid'; fields: FieldErrors } // 400 validation
  | { kind: 'server-error' } // 5xx, 413, 415, 400 bad_request
  | { kind: 'unreachable' }; // network error or non-JSON response
