import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { AuthService, LOGOUT_URL } from '../core/auth/auth.service';
import { AppShell } from './app-shell';

@Component({ template: '<h1>Images</h1>' })
class Page {}

describe('AppShell', () => {
  let http: HttpTestingController;
  let harness: RouterTestingHarness;
  let navigate: ReturnType<typeof vi.spyOn>;
  const el = () =>
    harness.routeNativeElement!.ownerDocument.querySelector('app-shell') as HTMLElement;
  const text = (sel: string) =>
    el().querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim() ?? null;
  const logoutButton = () => el().querySelector<HTMLButtonElement>('button.logout')!;

  beforeEach(async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          { path: '', component: AppShell, children: [{ path: 'images', component: Page }] },
        ]),
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    TestBed.inject(AuthService).user.set({ id: '0190a000-0000-7000-8000-000000000001', username: 'admin', isAdmin: true, mustChangePassword: false });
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
    expect(links).toEqual(['Images', 'Users', 'Settings']);
    expect(el().querySelector('nav a[href="/users"]')).not.toBeNull();
  });

  it('hides the Users nav item from everyone else (story 004 AC 4)', () => {
    TestBed.inject(AuthService).user.set({ id: '0190a000-0000-7000-8000-000000000002', username: 'alice', isAdmin: false, mustChangePassword: false });
    harness.detectChanges();
    const links = [...el().querySelectorAll('nav a')].map((a) => a.textContent?.trim());
    expect(links).toEqual(['Images', 'Settings']);
  });

  it('shows Settings to every user, linking to /settings (story 006)', () => {
    TestBed.inject(AuthService).user.set({ id: '0190a000-0000-7000-8000-000000000002', username: 'alice', isAdmin: false, mustChangePassword: false });
    harness.detectChanges();
    const link = el().querySelector<HTMLAnchorElement>('nav a[href="/settings"]');
    expect(link?.textContent?.trim()).toBe('Settings');
    expect(link?.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
  });
});
