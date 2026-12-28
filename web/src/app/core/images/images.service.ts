import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, map, of } from 'rxjs';

import { isRuntimeUnavailable } from '../runtime/runtime.model';
import { isContainerState } from '../containers/containers.model';
import {
  GetImageResult,
  IMAGES_URL,
  ImageDetail,
  ImageSummary,
  ImageTag,
  ListImagesResult,
  PruneImagesResult,
  RemoveImageResult,
  imageRouteId,
} from './images.model';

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

  /** GET /api/images/{id}. id is the 64-hex route form (see imageRouteId). */
  get(id: string): Observable<GetImageResult> {
    return this.http.get<{ image?: unknown }>(`${IMAGES_URL}/${encodeURIComponent(id)}`).pipe(
      map((b): GetImageResult =>
        isImageDetail(b?.image)
          ? { kind: 'ok', image: b.image }
          : { kind: 'failed', reason: 'unreachable' },
      ),
      catchError((err: unknown) => of(toGetResult(err))),
    );
  }

  /** DELETE /api/images/{id}. id is the full "sha256:…" form. */
  remove(id: string): Observable<RemoveImageResult> {
    return this.http.delete(`${IMAGES_URL}/${imageRouteId(id)}`).pipe(
      map((): RemoveImageResult => ({ kind: 'ok' })),
      catchError((err: unknown) => {
        const code = errorCode(err);
        if (code === 'not_found') return of<RemoveImageResult>({ kind: 'not-found' });
        if (code === 'image_in_use') return of<RemoveImageResult>({ kind: 'in-use' });
        return of(toRefusal(err));
      }),
    );
  }

  /** POST /api/images/prune: the engine deletes every untagged image no container uses. */
  prune(): Observable<PruneImagesResult> {
    return this.http
      .post<{ removed?: unknown; reclaimed?: unknown }>(`${IMAGES_URL}/prune`, null)
      .pipe(
        map((b): PruneImagesResult =>
          typeof b?.removed === 'number' && typeof b.reclaimed === 'number'
            ? { kind: 'ok', removed: b.removed, reclaimed: b.reclaimed }
            : { kind: 'failed', reason: 'unreachable' },
        ),
        catchError((err: unknown) => of(toRefusal(err))),
      );
  }
}

function errorCode(err: unknown): unknown {
  return err instanceof HttpErrorResponse
    ? (err.error as { error?: unknown } | null)?.error
    : undefined;
}

/** The failures deleting one image and pruning share. */
function toRefusal(err: unknown): Exclude<PruneImagesResult, { kind: 'ok' }> {
  const code = errorCode(err);
  if (code === 'image_busy' || code === 'images_busy') return { kind: 'busy' };
  const message = (err as { error?: { message?: unknown } | null }).error?.message;
  if (code === 'runtime_error' && typeof message === 'string') {
    return { kind: 'runtime-error', message };
  }
  return toResult(err);
}

function toGetResult(err: unknown): GetImageResult {
  if (err instanceof HttpErrorResponse) {
    const code = (err.error as { error?: unknown } | null)?.error;
    if (
      (err.status === 404 && code === 'not_found') ||
      (err.status === 400 && code === 'invalid_id')
    )
      return { kind: 'not-found' };
  }
  return toResult(err);
}

function toResult(err: unknown): Extract<ListImagesResult, { kind: 'runtime-down' | 'failed' }> {
  if (!(err instanceof HttpErrorResponse) || err.status === 0) {
    return { kind: 'failed', reason: 'unreachable' };
  }
  if (isRuntimeUnavailable(err.status, err.error)) return { kind: 'runtime-down' };
  const apiError = typeof (err.error as { error?: unknown } | null)?.error === 'string';
  return { kind: 'failed', reason: apiError ? 'server' : 'unreachable' };
}

function isImageTag(t: unknown): t is ImageTag {
  return (
    typeof t === 'object' &&
    t !== null &&
    typeof (t as Record<string, unknown>)['repository'] === 'string' &&
    typeof (t as Record<string, unknown>)['tag'] === 'string'
  );
}

function isImageDetail(v: unknown): v is ImageDetail {
  if (typeof v !== 'object' || v === null) return false;
  const r = v as Record<string, unknown>;
  return (
    typeof r['id'] === 'string' &&
    Array.isArray(r['tags']) &&
    r['tags'].every(isImageTag) &&
    typeof r['size'] === 'number' &&
    (r['created'] === null || typeof r['created'] === 'string') &&
    Array.isArray(r['containers']) &&
    r['containers'].every((c) => {
      const x = c as Record<string, unknown> | null;
      return (
        typeof x === 'object' &&
        x !== null &&
        typeof x['id'] === 'string' &&
        typeof x['name'] === 'string' &&
        isContainerState(x['state'])
      );
    })
  );
}

function isImageSummary(v: unknown): v is ImageSummary {
  if (typeof v !== 'object' || v === null) return false;
  const r = v as Record<string, unknown>;
  return (
    typeof r['id'] === 'string' &&
    Array.isArray(r['tags']) &&
    r['tags'].every(isImageTag) &&
    typeof r['size'] === 'number' &&
    (r['created'] === null || typeof r['created'] === 'string') &&
    typeof r['containers'] === 'number'
  );
}
