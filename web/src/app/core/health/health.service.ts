import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, map, of } from 'rxjs';

import { Health, HealthCheck } from './health.model';

export const HEALTH_URL = '/api/health';

@Injectable({ providedIn: 'root' })
export class HealthService {
  private readonly http = inject(HttpClient);

  /** Calls /api/health once. Never errors: failures map to a HealthCheck kind. */
  check(): Observable<HealthCheck> {
    return this.http.get<Health>(HEALTH_URL).pipe(
      map((health): HealthCheck => {
        if (!isHealth(health)) return { kind: 'server-unreachable' };
        if (health.db !== 'ok') return { kind: 'db-error', health };
        return health.runtime === 'unavailable' ? { kind: 'runtime-unavailable', health } : { kind: 'ok', health };
      }),
      catchError((err: unknown) => {
        if (err instanceof HttpErrorResponse && err.status === 503 && isHealth(err.error)) {
          return of<HealthCheck>({ kind: 'db-error', health: err.error });
        }
        return of<HealthCheck>({ kind: 'server-unreachable' });
      }),
    );
  }
}

function isHealth(v: unknown): v is Health {
  if (typeof v !== 'object' || v === null) return false;
  const h = v as Record<string, unknown>;
  return typeof h['version'] === 'string' && typeof h['db'] === 'string' && typeof h['runtime'] === 'string';
}
