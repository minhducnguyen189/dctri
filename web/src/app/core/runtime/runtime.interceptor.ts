import { HttpErrorResponse, HttpInterceptorFn } from '@angular/common/http';
import { inject } from '@angular/core';
import { catchError, throwError } from 'rxjs';

import { RuntimeStatusService } from './runtime-status.service';
import { isRuntimeUnavailable } from './runtime.model';

/**
 * A 503 runtime_unavailable from any API call means the container runtime
 * stopped answering: mark it down so AppShell shows the banner. The error
 * still reaches the caller.
 */
export const runtimeInterceptor: HttpInterceptorFn = (req, next) => {
  const runtime = inject(RuntimeStatusService);
  return next(req).pipe(
    catchError((err: unknown) => {
      if (
        err instanceof HttpErrorResponse &&
        req.url.startsWith('/api/') &&
        isRuntimeUnavailable(err.status, err.error)
      ) {
        runtime.markDown();
      }
      return throwError(() => err);
    }),
  );
};
