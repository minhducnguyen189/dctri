import { inject } from '@angular/core';
import { CanActivateChildFn, CanActivateFn, Router } from '@angular/router';
import { map } from 'rxjs';

import { SetupService } from './setup.service';

/**
 * For every route except /setup: while no user exists, go to /setup.
 * If the status can't be loaded, allow navigation; the server enforces setup.
 */
export const setupDoneGuard: CanActivateFn & CanActivateChildFn = () => {
  const router = inject(Router);
  return inject(SetupService)
    .load()
    .pipe(map((required) => (required === true ? router.parseUrl('/setup') : true)));
};

/** For /setup: once an account exists, go to /login. */
export const setupPendingGuard: CanActivateFn = () => {
  const router = inject(Router);
  return inject(SetupService)
    .load()
    .pipe(map((required) => (required === false ? router.parseUrl('/login') : true)));
};
