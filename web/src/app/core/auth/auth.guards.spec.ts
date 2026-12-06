import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { of } from 'rxjs';

import { User } from './auth.model';
import { adminGuard, authGuard, guestGuard, mustChangePasswordGuard, passwordChangedGuard } from './auth.guards';
import { AuthService } from './auth.service';

@Component({ template: 'page' })
class Page {}

describe('auth guards', () => {
  async function harness(user: User | null) {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          { path: 'login', component: Page, canActivate: [guestGuard] },
          { path: 'status', component: Page },
          { path: 'change-password', component: Page, canActivate: [authGuard, mustChangePasswordGuard] },
          {
            path: '',
            canActivateChild: [authGuard, passwordChangedGuard],
            children: [
              { path: 'images', component: Page },
              { path: 'users', component: Page, canActivate: [adminGuard] },
              { path: 'settings/password', component: Page },
            ],
          },
        ]),
        { provide: AuthService, useValue: { user: signal(user), loadSession: () => of(user) } },
      ],
    });
    return RouterTestingHarness.create();
  }

  const admin = { id: '0190a000-0000-7000-8000-000000000001', username: 'admin', isAdmin: true, mustChangePassword: false };

  it('signed out: /images redirects to /login with a returnUrl', async () => {
    const h = await harness(null);
    await h.navigateByUrl('/images?q=1');
    expect(TestBed.inject(Router).url).toBe('/login?returnUrl=%2Fimages%3Fq%3D1');
  });

  it('signed in: /images is allowed', async () => {
    const h = await harness(admin);
    await h.navigateByUrl('/images');
    expect(TestBed.inject(Router).url).toBe('/images');
  });

  it('signed in: /login redirects to /images', async () => {
    const h = await harness(admin);
    await h.navigateByUrl('/login');
    expect(TestBed.inject(Router).url).toBe('/images');
  });

  const alice = { id: '0190a000-0000-7000-8000-000000000002', username: 'alice', isAdmin: false, mustChangePassword: false };
  const bob = { id: '0190a000-0000-7000-8000-000000000003', username: 'bob', isAdmin: false, mustChangePassword: true };

  it('adminGuard: the admin reaches /users (story 004 AC 1)', async () => {
    const h = await harness(admin);
    await h.navigateByUrl('/users');
    expect(TestBed.inject(Router).url).toBe('/users');
  });

  it('adminGuard: a non-admin opening /users goes to /images (story 004 AC 4)', async () => {
    const h = await harness(alice);
    await h.navigateByUrl('/users');
    expect(TestBed.inject(Router).url).toBe('/images');
  });

  it('passwordChangedGuard: a flagged user goes to /change-password with a returnUrl', async () => {
    const h = await harness(bob);
    await h.navigateByUrl('/images?q=1');
    expect(TestBed.inject(Router).url).toBe('/change-password?returnUrl=%2Fimages%3Fq%3D1');
  });

  it('mustChangePasswordGuard: an unflagged user opening /change-password goes to /settings/password (story 006)', async () => {
    const h = await harness(alice);
    await h.navigateByUrl('/change-password');
    expect(TestBed.inject(Router).url).toBe('/settings/password');
  });

  it('mustChangePasswordGuard: signed out goes to /login', async () => {
    const h = await harness(null);
    await h.navigateByUrl('/change-password');
    expect(TestBed.inject(Router).url).toBe('/login?returnUrl=%2Fchange-password');
  });

  it('signed out: /login and /status are reachable', async () => {
    const h = await harness(null);
    await h.navigateByUrl('/login');
    expect(TestBed.inject(Router).url).toBe('/login');
    await h.navigateByUrl('/status');
    expect(TestBed.inject(Router).url).toBe('/status');
  });
});
