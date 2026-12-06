import { Routes } from '@angular/router';

import { authGuard, guestGuard } from './core/auth/auth.guards';
import { setupDoneGuard, setupPendingGuard } from './core/setup/setup.guards';
import { ImagesPlaceholderPage } from './images/images-placeholder-page';
import { LoginPage } from './login/login-page';
import { SetupPage } from './setup/setup-page';
import { AppShell } from './shell/app-shell';
import { StatusPage } from './status/status-page';

export const routes: Routes = [
  { path: 'setup', component: SetupPage, canActivate: [setupPendingGuard], title: 'Set up dctri' },
  {
    path: '',
    canActivateChild: [setupDoneGuard],
    children: [
      {
        path: 'login',
        component: LoginPage,
        canActivate: [guestGuard],
        title: 'Sign in · dctri',
      },
      { path: 'status', component: StatusPage, title: 'Status · dctri' },
      {
        path: '',
        component: AppShell,
        canActivate: [authGuard],
        canActivateChild: [authGuard],
        children: [
          { path: '', pathMatch: 'full', redirectTo: 'images' },
          { path: 'images', component: ImagesPlaceholderPage, title: 'Images · dctri' },
        ],
      },
    ],
  },
  { path: '**', redirectTo: '' },
];
