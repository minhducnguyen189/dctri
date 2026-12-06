import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, map, of } from 'rxjs';

import { isRuntimeUnavailable } from '../runtime/runtime.model';
import { IMAGES_URL, ImageSummary, ListImagesResult } from './images.model';

/** The host's images, read live from the container runtime. Never errors: every outcome maps to a result. */
@Injectable({ providedIn: 'root' })
export class ImagesService {
  private readonly http = inject(HttpClient);

  /** GET /api/images. */
  list(): Observable<ListImagesResult> {
    return this.http.get<{ images?: unknown }>(IMAGES_URL).pipe(
      map((b): ListImagesResult =>
        Array.isArray(b?.images) && b.images.every(isImageSummary)
          ? { kind: 'ok', images: b.images }
          : { kind: 'failed', reason: 'unreachable' },
      ),
      catchError((err: unknown) => of(toResult(err))),
    );
  }
}

function toResult(err: unknown): ListImagesResult {
  if (!(err instanceof HttpErrorResponse) || err.status === 0) {
    return { kind: 'failed', reason: 'unreachable' };
  }
  if (isRuntimeUnavailable(err.status, err.error)) return { kind: 'runtime-down' };
  const apiError = typeof (err.error as { error?: unknown } | null)?.error === 'string';
  return { kind: 'failed', reason: apiError ? 'server' : 'unreachable' };
}

function isImageSummary(v: unknown): v is ImageSummary {
  if (typeof v !== 'object' || v === null) return false;
  const r = v as Record<string, unknown>;
  return (
    typeof r['id'] === 'string' &&
    Array.isArray(r['tags']) &&
    r['tags'].every(
      (t) =>
        typeof t === 'object' &&
        t !== null &&
        typeof (t as Record<string, unknown>)['repository'] === 'string' &&
        typeof (t as Record<string, unknown>)['tag'] === 'string',
    ) &&
    typeof r['size'] === 'number' &&
    (r['created'] === null || typeof r['created'] === 'string') &&
    typeof r['containers'] === 'number'
  );
}
