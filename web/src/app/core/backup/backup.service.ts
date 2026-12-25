import { HttpClient, HttpErrorResponse, HttpResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, map, of } from 'rxjs';

import { BackupFailure, BackupResult } from './backup.model';

export const BACKUP_URL = '/api/backup';

const FILENAME = /filename="(dctri-backup-\d{8}-\d{6}\.tar\.gz)"/;

/** Backups of dctri's data (admin only). Never errors: every outcome maps to a result. */
@Injectable({ providedIn: 'root' })
export class BackupService {
  private readonly http = inject(HttpClient);

  /** POST /api/backup: makes a backup and downloads it. Unsubscribing cancels both. */
  download(): Observable<BackupResult> {
    return this.http.post(BACKUP_URL, null, { responseType: 'blob', observe: 'response' }).pipe(
      map(toResult),
      catchError((err: unknown) => of<BackupResult>({ kind: 'failed', reason: failure(err) })),
    );
  }
}

/** Anything but a named archive, such as a proxy's HTML page, must not be saved as a backup. */
function toResult(res: HttpResponse<Blob>): BackupResult {
  const filename = FILENAME.exec(res.headers.get('Content-Disposition') ?? '')?.[1];
  const type = res.headers.get('Content-Type');
  return res.body && filename && type === 'application/gzip'
    ? { kind: 'ok', filename, file: res.body }
    : { kind: 'failed', reason: 'unreachable' };
}

/** Decided by status alone: with responseType 'blob', error bodies are blobs too. */
function failure(err: unknown): BackupFailure {
  if (!(err instanceof HttpErrorResponse)) return 'unreachable';
  switch (err.status) {
    case 507:
      return 'disk-full';
    case 0: // no answer, or the connection dropped mid-download
    case 502:
    case 503:
    case 504: // a reverse proxy without dctri behind it
      return 'unreachable';
    default:
      return 'server';
  }
}
