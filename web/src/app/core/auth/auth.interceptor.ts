import { HttpErrorResponse, HttpInterceptorFn } from '@angular/common/http';
import { inject } from '@angular/core';
import { Router } from '@angular/router';
import { catchError, throwError } from 'rxjs';

import { AuthService, LOGIN_URL, LOGOUT_URL, SESSION_URL } from './auth.service';

/** Their callers handle a 401 themselves. */
const SELF_HANDLED = [LOGIN_URL, LOGOUT_URL, SESSION_URL];

/**
 * A 401 from any other API call means the session ended mid-use (expired, or
 * logged out in another tab): sign out locally and go to /login, then back.
 * A 403 password_change_required means this user must choose their own
 * password first: go to /change-password, then back.
 */
export const authInterceptor: HttpInterceptorFn = (req, next) => {
  const auth = inject(AuthService);
  const router = inject(Router);
  return next(req).pipe(
    catchError((err: unknown) => {
      const path = req.url.split('?', 1)[0];
      if (
        err instanceof HttpErrorResponse &&
        err.status === 401 &&
        path.startsWith('/api/') &&
        !SELF_HANDLED.includes(path)
      ) {
        auth.signedOut();
        const current = router.url;
        if (!current.startsWith('/login')) {
          void router.navigate(['/login'], {
            queryParams: { reason: 'expired', returnUrl: current },
          });
        }
      }
      if (
        err instanceof HttpErrorResponse &&
        err.status === 403 &&
        (err.error as { error?: unknown } | null)?.error === 'password_change_required'
      ) {
        auth.markMustChangePassword();
        const current = router.url;
        if (!current.startsWith('/change-password')) {
          void router.navigate(['/change-password'], { queryParams: { returnUrl: current } });
        }
      }
      return throwError(() => err);
    }),
  );
};
