import { provideHttpClient } from '@angular/common/http';
import { provideHttpClientTesting } from '@angular/common/http/testing';
import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { of } from 'rxjs';

import { routes } from './app.routes';
import { adminGuard } from './core/auth/auth.guards';
import { User } from './core/auth/auth.model';
import { AuthService } from './core/auth/auth.service';
import { SetupService } from './core/setup/setup.service';
import { ImagesPage } from './images/images-page';

/** The real route table, with the session and setup status stubbed (story 006). */
describe('app routes: settings', () => {
  async function harness(user: User | null) {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes),
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: SetupService, useValue: { load: () => of(false) } },
        {
          provide: AuthService,
          useValue: {
            user: signal(user),
            loadSession: () => of(user),
            logout: () => of({ kind: 'ok' }),
          },
        },
      ],
    });
    return RouterTestingHarness.create();
  }

  const alice: User = {
    id: '0190a000-0000-7000-8000-000000000002',
    username: 'alice',
    isAdmin: false,
    mustChangePassword: false,
  };
  const bob: User = {
    id: '0190a000-0000-7000-8000-000000000003',
    username: 'bob',
    isAdmin: false,
    mustChangePassword: true,
  };

  it('/settings opens Settings → Password for any signed-in user', async () => {
    const h = await harness(alice);
    await h.navigateByUrl('/settings');
    expect(TestBed.inject(Router).url).toBe('/settings/password');
    const el = h.routeNativeElement!;
    expect(el.querySelector('h1')?.textContent).toBe('Settings');
    expect(el.querySelector('app-password-settings-page app-change-password-form')).toBeTruthy();
    expect(el.querySelector('.tab.on')?.getAttribute('aria-current')).toBe('page');
    expect(el.querySelector('nav a[href="/settings"]')?.getAttribute('aria-current')).toBe('page');
    expect(document.title).toBe('Password · Settings · dctri');
  });

  it('/settings/backup opens Settings → Backup for the admin (story 024)', async () => {
    const h = await harness({ ...alice, username: 'admin', isAdmin: true });
    await h.navigateByUrl('/settings/backup');
    expect(TestBed.inject(Router).url).toBe('/settings/backup');
    const el = h.routeNativeElement!;
    expect(el.querySelector('app-backup-settings-page')).toBeTruthy();
    expect(el.querySelector('.tab.on')?.textContent?.trim()).toBe('Backup');
    expect(document.title).toBe('Backup · Settings · dctri');
  });

  it('/settings/backup sends other users to Images (story 024)', async () => {
    const h = await harness(alice);
    await h.navigateByUrl('/settings/backup');
    expect(TestBed.inject(Router).url).toBe('/images');
  });

  it('/settings/about opens Settings → About for any signed-in user', async () => {
    const h = await harness(alice);
    await h.navigateByUrl('/settings/about');
    expect(TestBed.inject(Router).url).toBe('/settings/about');
    expect(h.routeNativeElement!.querySelector('app-about-settings-page')).toBeTruthy();
    expect(document.title).toBe('About · Settings · dctri');
  });

  it('a flagged user opening /settings goes to /change-password first', async () => {
    const h = await harness(bob);
    await h.navigateByUrl('/settings');
    expect(TestBed.inject(Router).url).toBe('/change-password?returnUrl=%2Fsettings%2Fpassword');
  });

  it('signed out: /settings/password goes to /login', async () => {
    const h = await harness(null);
    await h.navigateByUrl('/settings/password');
    expect(TestBed.inject(Router).url).toBe('/login?returnUrl=%2Fsettings%2Fpassword');
  });
});

describe('app routes: runtime pages (story 007)', () => {
  const dataOf = (path: string) =>
    routes
      .flatMap((r) => r.children ?? [])
      .flatMap((r) => (r.children ? r.children : [r]))
      .find((r) => r.path === path)?.data;

  it('flags Images as a runtime page', () => {
    expect(dataOf('images')).toEqual({ runtime: true });
  });

  it('shows the image list on Images (story 008)', () => {
    const images = routes
      .flatMap((r) => r.children ?? [])
      .flatMap((r) => (r.children ? r.children : [r]))
      .find((r) => r.path === 'images');
    expect(images?.component).toBe(ImagesPage);
  });

  it('flags Containers and the image detail page as runtime pages (story 009)', () => {
    expect(dataOf('containers')).toEqual({ runtime: true });
    expect(dataOf('images/:id')).toEqual({ runtime: true });
  });

  it('does not flag Users, Settings or Scan queue (it reads only the database)', () => {
    expect(dataOf('users')?.['runtime']).toBeUndefined();
    expect(dataOf('scans')?.['runtime']).toBeUndefined();
    expect(dataOf('settings')?.['runtime']).toBeUndefined();
  });
});

describe('app routes: scan queue (story 011)', () => {
  it('routes /scans to the Scan queue page for every signed-in user', async () => {
    const scans = routes
      .flatMap((r) => r.children ?? [])
      .flatMap((r) => (r.children ? r.children : [r]))
      .find((r) => r.path === 'scans');
    expect(scans?.title).toBe('Scan queue · dctri');
    expect(scans?.canActivate).toBeUndefined();
    const { ScansPage } = await import('./scans/scans-page');
    expect(await (scans?.loadComponent as () => Promise<unknown>)()).toBe(ScansPage);
  });
});

describe('app routes: scan result (story 012)', () => {
  it('lazy-loads the scan result page at scans/:id, with no runtime flag', async () => {
    const page = routes
      .flatMap((r) => r.children ?? [])
      .flatMap((r) => (r.children ? r.children : [r]))
      .find((r) => r.path === 'scans/:id');
    expect(page?.title).toBe('Scan result · dctri');
    expect(page?.canActivate).toBeUndefined();
    expect(page?.data?.['runtime']).toBeUndefined();
    const { ScanResultPage } = await import('./scans/scan-result-page');
    expect(await (page?.loadComponent as () => Promise<unknown>)()).toBe(ScanResultPage);
  });
});

describe('app routes: scan history (story 014)', () => {
  const shellChildren = () =>
    routes.flatMap((r) => r.children ?? []).flatMap((r) => (r.children ? r.children : [r]));

  it('lazy-loads the scan history page at scans/history, with no runtime flag', async () => {
    const page = shellChildren().find((r) => r.path === 'scans/history');
    expect(page?.title).toBe('Scan history · dctri');
    expect(page?.canActivate).toBeUndefined();
    expect(page?.data?.['runtime']).toBeUndefined();
    const { ScanHistoryPage } = await import('./scans/scan-history-page');
    expect(await (page?.loadComponent as () => Promise<unknown>)()).toBe(ScanHistoryPage);
  });

  it('lists scans/history before scans/:id, so "history" is not read as a scan id', () => {
    const paths = shellChildren().map((r) => r.path);
    expect(paths.indexOf('scans/history')).toBeGreaterThanOrEqual(0);
    expect(paths.indexOf('scans/history')).toBeLessThan(paths.indexOf('scans/:id'));
  });
});

describe('app routes: compare scans (story 015)', () => {
  const shellChildren = () =>
    routes.flatMap((r) => r.children ?? []).flatMap((r) => (r.children ? r.children : [r]));

  it('lazy-loads the compare page at scans/compare, with no runtime flag', async () => {
    const page = shellChildren().find((r) => r.path === 'scans/compare');
    expect(page?.title).toBe('Compare scans · dctri');
    expect(page?.canActivate).toBeUndefined();
    expect(page?.data?.['runtime']).toBeUndefined();
    const { ScanComparePage } = await import('./scans/scan-compare-page');
    expect(await (page?.loadComponent as () => Promise<unknown>)()).toBe(ScanComparePage);
  });

  it('lists scans/compare before scans/:id, so "compare" is not read as a scan id', () => {
    const paths = shellChildren().map((r) => r.path);
    expect(paths.indexOf('scans/compare')).toBeGreaterThanOrEqual(0);
    expect(paths.indexOf('scans/compare')).toBeLessThan(paths.indexOf('scans/:id'));
  });
});

describe('app routes: image tabs (story 016)', () => {
  const shellChildren = () =>
    routes.flatMap((r) => r.children ?? []).flatMap((r) => (r.children ? r.children : [r]));
  const image = () => shellChildren().find((r) => r.path === 'images/:id');

  it('nests Overview and Upgrade under images/:id, which keeps the runtime flag', async () => {
    expect(image()?.data?.['runtime']).toBe(true);
    const [overview, upgrade] = image()?.children ?? [];
    expect([overview?.path, overview?.title]).toEqual(['', 'Image · dctri']);
    expect([upgrade?.path, upgrade?.title]).toEqual(['upgrade', 'Upgrade · Image · dctri']);
    // The shell reads the deepest route's data for the runtime banner.
    expect(overview?.data?.['runtime']).toBe(true);
    expect(upgrade?.data?.['runtime']).toBe(true);
    const { ImageOverview } = await import('./images/image-overview');
    const { ImageUpgradeTab } = await import('./images/image-upgrade-tab');
    expect(await (overview?.loadComponent as () => Promise<unknown>)()).toBe(ImageOverview);
    expect(await (upgrade?.loadComponent as () => Promise<unknown>)()).toBe(ImageUpgradeTab);
  });
});

describe('app routes: schedules (story 022)', () => {
  it('lazy-loads the Schedules page for the admin only, with no runtime flag', async () => {
    const page = routes
      .flatMap((r) => r.children ?? [])
      .flatMap((r) => (r.children ? r.children : [r]))
      .find((r) => r.path === 'schedules');
    expect(page?.title).toBe('Schedules · dctri');
    expect(page?.canActivate).toEqual([adminGuard]);
    expect(page?.data?.['runtime']).toBeUndefined();
    const { SchedulesPage } = await import('./schedules/schedules-page');
    expect(await (page?.loadComponent as () => Promise<unknown>)()).toBe(SchedulesPage);
  });
});
