import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { Component, computed, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { MatDialog } from '@angular/material/dialog';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { EMPTY } from 'rxjs';

import { AuthService, LOGOUT_URL } from '../core/auth/auth.service';
import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
import { RuntimeState, SETUP_DOCS_URL } from '../core/runtime/runtime.model';
import { updateInfo, updateRun } from '../core/update/update.fixtures';
import { UpdateInfo } from '../core/update/update.model';
import { UpdateService } from '../core/update/update.service';
import { AppShell } from './app-shell';
import { UpdateDialog } from './update-dialog';

@Component({ template: '<h1>Images</h1>' })
class Page {}

describe('AppShell', () => {
  let http: HttpTestingController;
  let harness: RouterTestingHarness;
  let navigate: ReturnType<typeof vi.spyOn>;
  let runtimeState: ReturnType<typeof signal<RuntimeState>>;
  let check: ReturnType<typeof vi.fn>;
  let update: ReturnType<typeof signal<UpdateInfo | null>>;
  let updatedTo: string | null;
  const el = () =>
    harness.routeNativeElement!.ownerDocument.querySelector('app-shell') as HTMLElement;
  const text = (sel: string) =>
    el().querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim() ?? null;
  const logoutButton = () => el().querySelector<HTMLButtonElement>('button.logout')!;

  beforeEach(async () => {
    runtimeState = signal<RuntimeState>({ kind: 'unknown' });
    check = vi.fn();
    update = signal<UpdateInfo | null>(null);
    updatedTo = null;
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          {
            path: '',
            component: AppShell,
            children: [
              { path: 'images', component: Page, data: { runtime: true } },
              { path: 'users', component: Page },
            ],
          },
        ]),
        { provide: RuntimeStatusService, useValue: { state: runtimeState.asReadonly(), check } },
        {
          provide: UpdateService,
          useValue: {
            info: update,
            running: computed(() => update()?.update?.status === 'running'),
            watch: () => EMPTY,
            takeUpdated: () => updatedTo,
          },
        },
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    TestBed.inject(AuthService).user.set({
      id: '0190a000-0000-7000-8000-000000000001',
      username: 'admin',
      isAdmin: true,
      mustChangePassword: false,
    });
    http = TestBed.inject(HttpTestingController);
    harness = await RouterTestingHarness.create('/images');
    navigate = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
  });

  afterEach(() => http.verify());

  async function clickLogout() {
    logoutButton().click();
    harness.detectChanges();
    await harness.fixture.whenStable();
  }

  async function flushLogout(status: number, body: object | null = null) {
    const req = http.expectOne(LOGOUT_URL);
    expect(req.request.method).toBe('POST');
    if (status === 0) req.error(new ProgressEvent('error'));
    else req.flush(body, { status, statusText: 'x' });
    harness.detectChanges();
    await harness.fixture.whenStable();
  }

  it('the sidebar names a new dctri version and opens the dialog', async () => {
    expect(el().querySelector('.update')).toBeNull();
    const show = async (info: UpdateInfo) => {
      update.set(info);
      harness.detectChanges();
      await harness.fixture.whenStable();
      return text('.update');
    };
    expect(await show(updateInfo())).toBe('Update available: 1.2.0');
    expect(await show(updateInfo({ update: updateRun() }))).toBe('Updating…');
    const failed = updateInfo({ update: updateRun({ status: 'rolled_back' }) });
    expect(await show(failed)).toBe('Update failed');
    const succeeded = updateRun({ status: 'succeeded' });
    expect(await show(updateInfo({ latest: null, update: succeeded }))).toBeNull();

    await show(updateInfo());
    const open = vi.spyOn(TestBed.inject(MatDialog), 'open').mockReturnValue(null as never);
    el().querySelector<HTMLButtonElement>('.update')!.click();
    await vi.waitFor(() => expect(open).toHaveBeenCalledWith(UpdateDialog, expect.anything()));
  });

  it('the sidebar shows the running version, linked to Settings → About', async () => {
    expect(el().querySelector('.version')).toBeNull(); // not known yet
    update.set(updateInfo({ latest: null }));
    harness.detectChanges();
    await harness.fixture.whenStable();
    expect(text('.version')).toBe('dctri 1.1.0');
    expect(el().querySelector('.version')?.getAttribute('href')).toBe('/settings/about');
  });

  it('shows the signed-in username and marks Images as the current page', () => {
    expect(text('.who')).toBe('Signed in as admin');
    const link = el().querySelector('a.nav')!;
    expect(link.textContent?.trim()).toBe('Images');
    expect(link.getAttribute('aria-current')).toBe('page');
    expect(link.classList).toContain('on');
  });

  it('Log out shows "Signing out…", ignores a second click and goes to /login (AC 4)', async () => {
    await clickLogout();
    expect(logoutButton().textContent?.trim()).toBe('Signing out…');
    expect(logoutButton().getAttribute('aria-disabled')).toBe('true');
    logoutButton().click();
    await flushLogout(204);
    expect(navigate).toHaveBeenCalledWith('/login?reason=signed-out', { replaceUrl: true });
    expect(TestBed.inject(AuthService).user()).toBeNull();
  });

  it('an unreachable server keeps the user signed in and shows the banner', async () => {
    await clickLogout();
    await flushLogout(0);
    expect(navigate).not.toHaveBeenCalled();
    expect(text('.logout-error')).toContain('Couldn’t sign out. The server didn’t respond');
    expect(el().querySelector('.logout-error')?.getAttribute('role')).toBe('alert');
    expect(logoutButton().textContent?.trim()).toBe('Log out');
  });

  it('a server error shows the logs wording', async () => {
    await clickLogout();
    await flushLogout(500, { error: 'internal' });
    expect(text('.logout-error')).toContain(
      'Something went wrong on the server, so you’re still signed in.',
    );
  });
  it('shows the Users nav item to the admin (story 004 AC 1)', () => {
    const links = [...el().querySelectorAll('nav a')].map((a) => a.textContent?.trim());
    expect(links).toEqual(['Images', 'Containers', 'Scans', 'Schedules', 'Users', 'Settings']);
    expect(el().querySelector('nav a[href="/users"]')).not.toBeNull();
  });

  it('hides the Users nav item from everyone else (story 004 AC 4)', () => {
    TestBed.inject(AuthService).user.set({
      id: '0190a000-0000-7000-8000-000000000002',
      username: 'alice',
      isAdmin: false,
      mustChangePassword: false,
    });
    harness.detectChanges();
    const links = [...el().querySelectorAll('nav a')].map((a) => a.textContent?.trim());
    expect(links).toEqual(['Images', 'Containers', 'Scans', 'Settings']); // Scans: every user (story 011)
    expect(el().querySelector('nav a[href="/scans"]')).not.toBeNull();
    expect(el().querySelector('nav a[href="/schedules"]')).toBeNull(); // admin only (story 022)
  });

  it('shows Settings to every user, linking to /settings (story 006)', () => {
    TestBed.inject(AuthService).user.set({
      id: '0190a000-0000-7000-8000-000000000002',
      username: 'alice',
      isAdmin: false,
      mustChangePassword: false,
    });
    harness.detectChanges();
    const link = el().querySelector<HTMLAnchorElement>('nav a[href="/settings"]');
    expect(link?.textContent?.trim()).toBe('Settings');
    expect(link?.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
  });

  describe('container runtime (story 007)', () => {
    const banner = () => el().querySelector('.runtime-status app-banner');
    function setState(state: RuntimeState) {
      runtimeState.set(state);
      harness.detectChanges();
    }

    it('checks the runtime when the shell opens', () => {
      expect(check).toHaveBeenCalled();
    });

    it('checks the runtime again on every navigation to a runtime page', async () => {
      navigate.mockRestore();
      await harness.navigateByUrl('/users');
      check.mockClear();
      await harness.navigateByUrl('/users');
      expect(check).not.toHaveBeenCalled();
      await harness.navigateByUrl('/images');
      expect(check).toHaveBeenCalledTimes(1);
    });

    it('leaves the host label empty while the first check is pending', () => {
      expect(text('.host')).toBe('');
      expect(banner()).toBeNull();
    });

    it('shows the engine and version in the top bar when up (AC 1, 2)', () => {
      setState({ kind: 'up', info: { runtime: 'docker', version: '27.3.1' } });
      expect(text('.host')).toBe('Host: Docker 27.3.1');
      setState({ kind: 'up', info: { runtime: 'podman', version: '5.2.0' } });
      expect(text('.host')).toBe('Host: Podman 5.2.0');
      expect(banner()).toBeNull();
    });

    it('shows the banner with the setup docs link on a runtime page when down (AC 4)', () => {
      setState({ kind: 'down' });
      expect(text('.host')).toBe('Host: Not connected');
      expect(el().querySelector('.host app-status-chip')?.classList).toContain('warn');
      expect(banner()?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
        'Container runtime not reachable. Mount the Docker or Podman socket into the dctri container. dctri checks again every 10 seconds. Setup docs',
      );
      const link = banner()!.querySelector<HTMLAnchorElement>('a')!;
      expect(link.href).toBe(SETUP_DOCS_URL);
      expect(link.target).toBe('_blank');
      expect(el().querySelector('.runtime-status')?.getAttribute('role')).toBe('status');
      expect(text('h1')).toBe('Images'); // the page still renders, no error page
    });

    it('hides the banner again once the runtime is back (AC 5)', () => {
      setState({ kind: 'down' });
      expect(banner()).not.toBeNull();
      setState({ kind: 'up', info: { runtime: 'docker', version: '27.3.1' } });
      expect(banner()).toBeNull();
      expect(text('.host')).toBe('Host: Docker 27.3.1');
    });

    it('shows no banner on pages that are not runtime pages', async () => {
      setState({ kind: 'down' });
      navigate.mockRestore(); // beforeEach mocks navigateByUrl for the logout tests
      await harness.navigateByUrl('/users');
      harness.detectChanges();
      expect(banner()).toBeNull();
      expect(text('.host')).toBe('Host: Not connected');
      await harness.navigateByUrl('/images');
      harness.detectChanges();
      expect(banner()).not.toBeNull();
    });
  });
});
