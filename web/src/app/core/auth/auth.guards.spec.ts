import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { of } from 'rxjs';

import { User } from './auth.model';
import { authGuard, guestGuard } from './auth.guards';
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
          {
            path: '',
            canActivateChild: [authGuard],
            children: [{ path: 'images', component: Page }],
          },
        ]),
        { provide: AuthService, useValue: { user: signal(user), loadSession: () => of(user) } },
      ],
    });
    return RouterTestingHarness.create();
  }

  const admin = { id: 1, username: 'admin', isAdmin: true };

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

  it('signed out: /login and /status are reachable', async () => {
    const h = await harness(null);
    await h.navigateByUrl('/login');
    expect(TestBed.inject(Router).url).toBe('/login');
    await h.navigateByUrl('/status');
    expect(TestBed.inject(Router).url).toBe('/status');
  });
});
