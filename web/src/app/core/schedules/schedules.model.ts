export type Frequency = 'daily' | 'weekly' | 'cron';
export type ScheduleScope = 'all' | 'selected';

/** POST /api/schedules and PUT /api/schedules/{id} request. */
export interface ScheduleInput {
  name: string;
  frequency: Frequency;
  /** "02:00", in the server's timezone; "" for cron. */
  time: string;
  /** 0 = Sunday … 6; null unless weekly. */
  weekday: number | null;
  /** 5 fields; "" unless cron. */
  cron: string;
  scope: ScheduleScope;
  /** "nginx", "ghcr.io/org/app"; empty for scope "all". */
  repositories: string[];
  enabled: boolean;
}

/** Why a run could not queue its scans; "" when it could. */
export type RunError = '' | 'runtime_unavailable' | 'list_images' | 'internal';

/** A schedule's latest run. The counts change until pending is 0. */
export interface LastRun {
  /** When the run was due: RFC 3339 with the server's offset. */
  at: string;
  succeeded: number;
  failed: number;
  /** Scans still queued or running. */
  pending: number;
  error: RunError;
}

/** A row of GET /api/schedules (admin only). */
export interface Schedule extends ScheduleInput {
  /** UUIDv7. */
  id: string;
  /** RFC 3339 with the server's offset; null when disabled. */
  nextRun: string | null;
  /** null until it has run. */
  lastRun: LastRun | null;
}

export type ScheduleFieldErrors = Partial<Record<keyof ScheduleInput, string>>;

export type ListSchedulesResult =
  | { kind: 'ok'; timezone: string; schedules: Schedule[] }
  | { kind: 'failed'; reason: 'unreachable' | 'server' };

export type SaveScheduleResult =
  | { kind: 'ok'; schedule: Schedule } // 200, 201
  | { kind: 'field-errors'; fields: ScheduleFieldErrors } // 400 validation, 409 name_taken
  | { kind: 'not-found' } // 404 not_found (deleted meanwhile)
  | { kind: 'server-error' } // 5xx, 403, other API errors
  | { kind: 'unreachable' }; // network error or non-JSON response

export type DeleteScheduleResult =
  | { kind: 'ok' } // 204
  | { kind: 'not-found' } // 404 not_found (already deleted)
  | { kind: 'server-error' }
  | { kind: 'unreachable' };
