import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, map, of } from 'rxjs';

import {
  DeleteScheduleResult,
  LastRun,
  ListSchedulesResult,
  SaveScheduleResult,
  Schedule,
  ScheduleFieldErrors,
  ScheduleInput,
} from './schedules.model';

export const SCHEDULES_URL = '/api/schedules';

/** Scan schedules (admin only). Never errors: every outcome maps to a result. */
@Injectable({ providedIn: 'root' })
export class SchedulesService {
  private readonly http = inject(HttpClient);

  /** GET /api/schedules, sorted by name. */
  list(): Observable<ListSchedulesResult> {
    return this.http.get<{ timezone?: unknown; schedules?: unknown }>(SCHEDULES_URL).pipe(
      map((b): ListSchedulesResult =>
        typeof b?.timezone === 'string' &&
        Array.isArray(b.schedules) &&
        b.schedules.every(isSchedule)
          ? { kind: 'ok', timezone: b.timezone, schedules: b.schedules }
          : { kind: 'failed', reason: 'unreachable' },
      ),
      catchError((err: unknown) =>
        of<ListSchedulesResult>({
          kind: 'failed',
          reason: failure(err).kind === 'unreachable' ? 'unreachable' : 'server',
        }),
      ),
    );
  }

  /** POST /api/schedules. */
  create(input: ScheduleInput): Observable<SaveScheduleResult> {
    return this.save(this.http.post<{ schedule?: unknown }>(SCHEDULES_URL, input));
  }

  /** PUT /api/schedules/{id}: replaces every setting, and recalculates the next run. */
  update(id: string, input: ScheduleInput): Observable<SaveScheduleResult> {
    return this.save(this.http.put<{ schedule?: unknown }>(`${SCHEDULES_URL}/${id}`, input));
  }

  /** DELETE /api/schedules/{id}. The scans it triggered stay in history. */
  delete(id: string): Observable<DeleteScheduleResult> {
    return this.http.delete(`${SCHEDULES_URL}/${id}`).pipe(
      map((): DeleteScheduleResult => ({ kind: 'ok' })),
      catchError((err: unknown) => of(failure(err))),
    );
  }

  private save(request: Observable<{ schedule?: unknown }>): Observable<SaveScheduleResult> {
    return request.pipe(
      map((b): SaveScheduleResult =>
        isSchedule(b?.schedule) ? { kind: 'ok', schedule: b.schedule } : { kind: 'unreachable' },
      ),
      catchError((err: unknown) => of(fieldErrors(err) ?? failure(err))),
    );
  }
}

function isApiError(body: unknown): body is { error: string; fields?: unknown } {
  return (
    typeof body === 'object' &&
    body !== null &&
    typeof (body as { error?: unknown }).error === 'string'
  );
}

function fieldErrors(err: unknown): SaveScheduleResult | null {
  if (!(err instanceof HttpErrorResponse) || !isApiError(err.error)) return null;
  const { error, fields } = err.error;
  const known =
    (err.status === 400 && error === 'validation') ||
    (err.status === 409 && error === 'name_taken');
  return known && typeof fields === 'object' && fields !== null
    ? { kind: 'field-errors', fields: fields as ScheduleFieldErrors }
    : null;
}

function failure(err: unknown): { kind: 'not-found' | 'server-error' | 'unreachable' } {
  if (!(err instanceof HttpErrorResponse) || err.status === 0 || !isApiError(err.error))
    return { kind: 'unreachable' };
  if (err.status === 404 && err.error.error === 'not_found') return { kind: 'not-found' };
  return { kind: 'server-error' };
}

function isLastRun(v: unknown): v is LastRun {
  if (typeof v !== 'object' || v === null) return false;
  const l = v as LastRun;
  return (
    typeof l.at === 'string' &&
    [l.succeeded, l.failed, l.pending].every((n) => typeof n === 'number') &&
    typeof l.error === 'string'
  );
}

function isSchedule(v: unknown): v is Schedule {
  if (typeof v !== 'object' || v === null) return false;
  const s = v as Schedule;
  return (
    typeof s.id === 'string' &&
    typeof s.name === 'string' &&
    ['daily', 'weekly', 'cron'].includes(s.frequency) &&
    typeof s.time === 'string' &&
    (s.weekday === null || typeof s.weekday === 'number') &&
    typeof s.cron === 'string' &&
    ['all', 'selected'].includes(s.scope) &&
    Array.isArray(s.repositories) &&
    typeof s.enabled === 'boolean' &&
    (s.nextRun === null || typeof s.nextRun === 'string') &&
    (s.lastRun === null || isLastRun(s.lastRun))
  );
}
