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

/** For /login: a signed-in user goes straight to the app. */
export const guestGuard: CanActivateFn = () => {
  const router = inject(Router);
  return inject(AuthService)
    .loadSession()
    .pipe(map((user) => (user ? router.parseUrl(DEFAULT_AFTER_LOGIN) : true)));
};
