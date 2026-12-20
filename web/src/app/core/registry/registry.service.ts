import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, map, of } from 'rxjs';

import { TagListResult, isRegistryError, isTagList, registryTagsUrl } from './registry.model';

/** Newer tags on public registries (story 016). Never errors: every outcome maps to a result. */
@Injectable({ providedIn: 'root' })
export class RegistryService {
  private readonly http = inject(HttpClient);

  /** GET /api/registry/tags?ref=…; refresh skips the server's 1-hour cache. */
  tags(ref: string, refresh = false): Observable<TagListResult> {
    return this.http.get<unknown>(registryTagsUrl(ref, refresh)).pipe(
      map((b): TagListResult =>
        isTagList(b) ? { kind: 'ok', list: b } : { kind: 'failed', reason: 'unreachable' },
      ),
      catchError((err: unknown) => of(toResult(err))),
    );
  }
}

function toResult(err: unknown): TagListResult {
  if (!(err instanceof HttpErrorResponse) || err.status === 0) {
    return { kind: 'failed', reason: 'unreachable' };
  }
  const body: unknown = err.error;
  if ((err.status === 502 || err.status === 422) && isRegistryError(body)) {
    const { code, registry, repository, host, retryAfter } = body;
    return { kind: 'registry-error', error: { code, registry, repository, host, retryAfter } };
  }
  const code = (body as { error?: unknown } | null)?.error;
  if (err.status === 400 && code === 'invalid_ref') return { kind: 'invalid-ref' };
  return { kind: 'failed', reason: typeof code === 'string' ? 'server' : 'unreachable' };
}
