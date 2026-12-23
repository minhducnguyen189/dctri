import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, map, of } from 'rxjs';

import { isRuntimeUnavailable } from '../runtime/runtime.model';
import {
  GetUpgradeResult,
  ListUpgradesResult,
  StartUpgradeResult,
  UPGRADES_URL,
  UpgradeOptionsResult,
  UpgradeProblem,
  isUpgrade,
  isUpgradeBlock,
  isUpgradeDetail,
  isUpgradeSource,
  startUpgradeUrl,
  upgradeOptionsUrl,
  upgradeUrl,
} from './upgrades.model';

const UNREACHABLE = { kind: 'problem', problem: { kind: 'unreachable' } } as const;

/** Container upgrades (story 021). Never errors: every outcome maps to a result. */
@Injectable({ providedIn: 'root' })
export class UpgradesService {
  private readonly http = inject(HttpClient);

  /** GET /api/containers/{id}/upgrade-options. */
  options(containerId: string): Observable<UpgradeOptionsResult> {
    return this.http.get<unknown>(upgradeOptionsUrl(containerId)).pipe(
      map((b): UpgradeOptionsResult =>
        isUpgradeSource(b) ? { kind: 'ok', source: b } : UNREACHABLE,
      ),
      catchError((err: unknown) => of(toRefused(err))),
    );
  }

  /** POST /api/containers/{id}/upgrade: ref and imageId come from one of its options. */
  start(containerId: string, ref: string, imageId: string): Observable<StartUpgradeResult> {
    return this.http.post<unknown>(startUpgradeUrl(containerId), { ref, imageId }).pipe(
      map((b): StartUpgradeResult => (isUpgrade(b) ? { kind: 'ok', upgrade: b } : UNREACHABLE)),
      catchError((err: unknown) => {
        if (err instanceof HttpErrorResponse && err.status === 409) {
          const body: unknown = err.error;
          if (errorCode(err) === 'upgrade_blocked' && isUpgradeBlock(body)) {
            const block = { code: body.code, detail: body.detail };
            return of<StartUpgradeResult>({ kind: 'blocked', block });
          }
        }
        return of<StartUpgradeResult>(toRefused(err));
      }),
    );
  }

  /** GET /api/upgrades: the 10 newest, running ones first. */
  list(): Observable<ListUpgradesResult> {
    return this.http.get<{ upgrades?: unknown }>(UPGRADES_URL).pipe(
      map((b): ListUpgradesResult =>
        Array.isArray(b?.upgrades) && b.upgrades.every(isUpgrade)
          ? { kind: 'ok', upgrades: b.upgrades }
          : { kind: 'failed' },
      ),
      catchError(() => of<ListUpgradesResult>({ kind: 'failed' })),
    );
  }

  /** GET /api/upgrades/{id}, with the failed container's last log lines. */
  get(id: string): Observable<GetUpgradeResult> {
    return this.http.get<unknown>(upgradeUrl(id)).pipe(
      map((b): GetUpgradeResult =>
        isUpgradeDetail(b) ? { kind: 'ok', upgrade: b } : { kind: 'failed' },
      ),
      catchError(() => of<GetUpgradeResult>({ kind: 'failed' })),
    );
  }
}

function errorCode(err: HttpErrorResponse): string | null {
  const code = (err.error as { error?: unknown } | null)?.error;
  return typeof code === 'string' ? code : null;
}

function toRefused(err: unknown): Exclude<UpgradeOptionsResult, { kind: 'ok' }> {
  if (!(err instanceof HttpErrorResponse) || err.status === 0) return UNREACHABLE;
  if (isRuntimeUnavailable(err.status, err.error)) return { kind: 'runtime-down' };
  const problem = (p: UpgradeProblem) => ({ kind: 'problem', problem: p }) as const;
  const code = errorCode(err);
  switch (code) {
    case 'container_not_found':
      return { kind: 'gone' };
    case 'image_changed':
      return problem({ kind: 'image-changed' });
    case 'container_not_running':
      return problem({ kind: 'not-running' });
    case 'upgrade_in_progress':
      return problem({ kind: 'busy' });
    case 'self_container':
      return problem({ kind: 'self' });
    case 'runtime_error': {
      const message = (err.error as { message?: unknown }).message;
      return problem(
        typeof message === 'string' ? { kind: 'runtime-error', message } : { kind: 'server' },
      );
    }
    default:
      return code ? problem({ kind: 'server' }) : UNREACHABLE;
  }
}
