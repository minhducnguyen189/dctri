import { inject } from '@angular/core';
import { CanActivateChildFn, CanActivateFn, Router } from '@angular/router';
import { map } from 'rxjs';

import { AuthService } from './auth.service';
import { DEFAULT_AFTER_LOGIN } from './return-url';

/**
 * For the signed-in area: without a session, go to /login and come back
 * afterwards. Fails closed: if the session can't be loaded, that's signed out.
 */
export const authGuard: CanActivateFn & CanActivateChildFn = (_route, state) => {
  const router = inject(Router);
  return inject(AuthService)
    .loadSession()
    .pipe(
      map((user) =>
        user ? true : router.createUrlTree(['/login'], { queryParams: { returnUrl: state.url } }),
      ),
    );
};

/**
 * For the signed-in area: a user who still has the admin's initial password
 * goes to /change-password first, then comes back. Runs after authGuard.
 */
export const passwordChangedGuard: CanActivateFn & CanActivateChildFn = (_route, state) => {
  const router = inject(Router);
  return inject(AuthService)
    .loadSession()
    .pipe(
      map((user) =>
        user?.mustChangePassword
          ? router.createUrlTree(['/change-password'], { queryParams: { returnUrl: state.url } })
          : true,
      ),
    );
};

/** Where a signed-in user changes their own password. */
export const SETTINGS_PASSWORD_URL = '/settings/password';

/**
 * For /change-password (story 004): only users who must change it. Everyone
 * else changes their password in Settings → Password (story 006).
 */
export const mustChangePasswordGuard: CanActivateFn = () => {
  const router = inject(Router);
  return inject(AuthService)
    .loadSession()
    .pipe(map((user) => (user?.mustChangePassword ? true : router.parseUrl(SETTINGS_PASSWORD_URL))));
};

/** For user management: everyone but the admin goes to the default page. */
export const adminGuard: CanActivateFn = () => {
  const router = inject(Router);
  return inject(AuthService)
    .loadSession()
    .pipe(map((user) => (user?.isAdmin ? true : router.parseUrl(DEFAULT_AFTER_LOGIN))));
};

/** For /login: a signed-in user goes straight to the app. */
export const guestGuard: CanActivateFn = () => {
  const router = inject(Router);
  return inject(AuthService)
    .loadSession()
    .pipe(map((user) => (user ? router.parseUrl(DEFAULT_AFTER_LOGIN) : true)));
};
