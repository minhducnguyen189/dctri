import { Routes } from '@angular/router';

import { setupDoneGuard, setupPendingGuard } from './core/setup/setup.guards';
import { LoginPlaceholderPage } from './login/login-placeholder-page';
import { SetupPage } from './setup/setup-page';
import { StatusPage } from './status/status-page';

export const routes: Routes = [
  { path: 'setup', component: SetupPage, canActivate: [setupPendingGuard], title: 'Set up dctri' },
  {
    path: '',
    canActivateChild: [setupDoneGuard],
    children: [
      { path: '', component: StatusPage, title: 'dctri' },
      { path: 'login', component: LoginPlaceholderPage, title: 'Sign in · dctri' },
    ],
  },
  { path: '**', redirectTo: '' },
];
