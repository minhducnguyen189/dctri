import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRouteSnapshot, Router, RouterStateSnapshot, UrlTree, provideRouter } from '@angular/router';
import { Observable, firstValueFrom, of } from 'rxjs';

import { setupDoneGuard, setupPendingGuard } from './setup.guards';
import { SetupService } from './setup.service';

describe('setup guards', () => {
  function run(guard: typeof setupDoneGuard | typeof setupPendingGuard, status: boolean | null) {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: SetupService, useValue: { required: signal(status), load: () => of(status) } },
      ],
    });
    const result = TestBed.runInInjectionContext(() =>
      guard({} as ActivatedRouteSnapshot, {} as RouterStateSnapshot),
    ) as Observable<boolean | UrlTree>;
    return firstValueFrom(result);
  }

  const url = (v: boolean | UrlTree) => (v instanceof UrlTree ? TestBed.inject(Router).serializeUrl(v) : v);

  it('setupDoneGuard redirects to /setup while setup is required', async () => {
    expect(url(await run(setupDoneGuard, true))).toBe('/setup');
  });

  it('setupDoneGuard allows navigation once set up', async () => {
    expect(await run(setupDoneGuard, false)).toBe(true);
  });

  it('setupPendingGuard redirects to /login once set up', async () => {
    expect(url(await run(setupPendingGuard, false))).toBe('/login');
  });

  it('setupPendingGuard allows /setup while setup is required', async () => {
    expect(await run(setupPendingGuard, true)).toBe(true);
  });

  it('both guards allow navigation when the status is unknown', async () => {
    expect(await run(setupDoneGuard, null)).toBe(true);
    TestBed.resetTestingModule();
    expect(await run(setupPendingGuard, null)).toBe(true);
  });
});
