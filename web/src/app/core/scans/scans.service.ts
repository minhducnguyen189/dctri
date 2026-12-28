import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, map, of } from 'rxjs';

import { isRuntimeUnavailable } from '../runtime/runtime.model';
import {
  DeleteScanResult,
  EnqueueResult,
  GetScanResult,
  LatestScansResult,
  ListScansResult,
  SCANS_LATEST_URL,
  ScanCompareResult,
  ScanHistoryResult,
  ScanLogResult,
  SCANS_URL,
  isEnqueuedJob,
  isFinding,
  isScanComparison,
  isScanDetail,
  isScanJob,
  scanCompareUrl,
  scanHistoryUrl,
  scanUrl,
} from './scans.model';

type Failed = { kind: 'failed'; reason: 'server' | 'unreachable' };
const UNREACHABLE: Failed = { kind: 'failed', reason: 'unreachable' };

/** The scan endpoints. Never errors: every outcome maps to a result. */
@Injectable({ providedIn: 'root' })
export class ScansService {
  private readonly http = inject(HttpClient);

  /** POST /api/scans: one job per image id. */
  enqueue(imageIds: string[]): Observable<EnqueueResult> {
    return this.http.post<{ jobs?: unknown; missing?: unknown }>(SCANS_URL, { imageIds }).pipe(
      map((b): EnqueueResult =>
        Array.isArray(b?.jobs) &&
        b.jobs.every(isEnqueuedJob) &&
        Array.isArray(b.missing) &&
        b.missing.every((m) => typeof m === 'string')
          ? { kind: 'ok', jobs: b.jobs, missing: b.missing }
          : UNREACHABLE,
      ),
      catchError((err: unknown) =>
        of<EnqueueResult>(
          err instanceof HttpErrorResponse && isRuntimeUnavailable(err.status, err.error)
            ? { kind: 'runtime-down' }
            : toFailed(err),
        ),
      ),
    );
  }

  /** GET /api/scans: queued and running jobs, and the newest finished ones. */
  list(): Observable<ListScansResult> {
    return this.http.get<{ active?: unknown; recent?: unknown }>(SCANS_URL).pipe(
      map((b): ListScansResult =>
        Array.isArray(b?.active) &&
        b.active.every(isScanJob) &&
        Array.isArray(b.recent) &&
        b.recent.every(isScanJob)
          ? { kind: 'ok', active: b.active, recent: b.recent }
          : UNREACHABLE,
      ),
      catchError((err: unknown) => of(toFailed(err))),
    );
  }

  /** GET /api/scans/latest: each image's newest job and newest succeeded job. */
  latest(): Observable<LatestScansResult> {
    return this.http.get<{ scans?: unknown; succeeded?: unknown }>(SCANS_LATEST_URL).pipe(
      map((b): LatestScansResult =>
        Array.isArray(b?.scans) &&
        b.scans.every(isScanJob) &&
        Array.isArray(b.succeeded) &&
        b.succeeded.every(isScanJob)
          ? { kind: 'ok', scans: b.scans, succeeded: b.succeeded }
          : UNREACHABLE,
      ),
      catchError((err: unknown) => of(toFailed(err))),
    );
  }

  /** GET /api/scans/history?repo=…: every scan of one repository, newest first. */
  history(repo: string): Observable<ScanHistoryResult> {
    return this.http.get<{ repository?: unknown; scans?: unknown }>(scanHistoryUrl(repo)).pipe(
      map((b): ScanHistoryResult =>
        typeof b?.repository === 'string' && Array.isArray(b.scans) && b.scans.every(isScanJob)
          ? { kind: 'ok', repository: b.repository, scans: b.scans }
          : UNREACHABLE,
      ),
      catchError((err: unknown) =>
        of<ScanHistoryResult>(
          err instanceof HttpErrorResponse &&
            err.status === 400 &&
            (err.error as { error?: unknown } | null)?.error === 'invalid_repository'
            ? { kind: 'invalid' }
            : toFailed(err),
        ),
      ),
    );
  }

  /** GET /api/scans/compare?a=…&b=…: two succeeded scans diffed (story 015). */
  compare(a: string, b: string): Observable<ScanCompareResult> {
    return this.http.get<unknown>(scanCompareUrl(a, b)).pipe(
      map((b): ScanCompareResult =>
        isScanComparison(b) ? { kind: 'ok', comparison: b } : UNREACHABLE,
      ),
      catchError((err: unknown): Observable<ScanCompareResult> => {
        if (err instanceof HttpErrorResponse) {
          const code = apiError(err);
          if (err.status === 400 && code === 'invalid_ids') return of({ kind: 'invalid' });
          if (err.status === 404 && code === 'not_found') return of({ kind: 'not-found' });
          if (err.status === 409 && code === 'not_succeeded') return of({ kind: 'not-succeeded' });
        }
        return of(toFailed(err));
      }),
    );
  }

  /** GET /api/scans/{id}: one scan and, when it succeeded, its findings. */
  get(id: string): Observable<GetScanResult> {
    return this.http.get<{ scan?: unknown; findings?: unknown }>(scanUrl(id)).pipe(
      map((b): GetScanResult =>
        isScanDetail(b?.scan) && Array.isArray(b.findings) && b.findings.every(isFinding)
          ? { kind: 'ok', scan: b.scan, findings: b.findings }
          : UNREACHABLE,
      ),
      catchError((err: unknown) =>
        of<GetScanResult>(
          err instanceof HttpErrorResponse &&
            err.status === 404 &&
            (err.error as { error?: unknown } | null)?.error === 'not_found'
            ? { kind: 'not-found' }
            : toFailed(err),
        ),
      ),
    );
  }

  /** GET /api/scans/{id}/log: the console log, live while the scan runs. */
  log(id: string): Observable<ScanLogResult> {
    return this.http.get<{ log?: unknown }>(`${scanUrl(id)}/log`).pipe(
      map((b): ScanLogResult =>
        typeof b?.log === 'string' ? { kind: 'ok', log: b.log } : UNREACHABLE,
      ),
      catchError((err: unknown) => of(toFailed(err))),
    );
  }

  /** DELETE /api/scans/{id}: takes a scan out of the queue, or deletes a finished one. */
  delete(id: string): Observable<DeleteScanResult> {
    return this.http.delete(scanUrl(id)).pipe(
      map((): DeleteScanResult => ({ kind: 'ok' })),
      catchError((err: unknown): Observable<DeleteScanResult> => {
        if (err instanceof HttpErrorResponse) {
          const code = apiError(err);
          if (err.status === 404 && code === 'not_found') return of({ kind: 'not-found' });
          if (err.status === 409 && code === 'scan_running') return of({ kind: 'running' });
        }
        return of(toFailed(err));
      }),
    );
  }
}

/** The API error code of an HTTP error body, e.g. "not_found". */
function apiError(err: HttpErrorResponse): unknown {
  return (err.error as { error?: unknown } | null)?.error;
}

function toFailed(err: unknown): Failed {
  if (!(err instanceof HttpErrorResponse) || err.status === 0) return UNREACHABLE;
  const apiError = typeof (err.error as { error?: unknown } | null)?.error === 'string';
  return { kind: 'failed', reason: apiError ? 'server' : 'unreachable' };
}
