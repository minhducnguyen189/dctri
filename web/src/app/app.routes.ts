import { Routes } from '@angular/router';

import { ChangePasswordPage } from './change-password/change-password-page';
import {
  adminGuard,
  authGuard,
  guestGuard,
  mustChangePasswordGuard,
  passwordChangedGuard,
} from './core/auth/auth.guards';
import { setupDoneGuard, setupPendingGuard } from './core/setup/setup.guards';
import { ImagesPage } from './images/images-page';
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
        path: 'change-password',
        component: ChangePasswordPage,
        canActivate: [authGuard, mustChangePasswordGuard],
        title: 'Choose a new password · dctri',
      },
      {
        path: '',
        component: AppShell,
        canActivate: [authGuard, passwordChangedGuard],
        canActivateChild: [authGuard, passwordChangedGuard],
        children: [
          { path: '', pathMatch: 'full', redirectTo: 'images' },
          {
            path: 'images',
            component: ImagesPage,
            title: 'Images · dctri',
            data: { runtime: true }, // shows the runtime banner while the runtime is down
          },
          {
            path: 'images/:id',
            loadComponent: () =>
              import('./images/image-detail-page').then((m) => m.ImageDetailPage),
            data: { runtime: true },
            // Tabs (story 016). They read the loaded image from ImageContext, and repeat
            // the runtime flag because the shell reads the deepest route's data.
            children: [
              {
                path: '',
                pathMatch: 'full',
                loadComponent: () => import('./images/image-overview').then((m) => m.ImageOverview),
                title: 'Image · dctri',
                data: { runtime: true },
              },
              {
                path: 'upgrade',
                loadComponent: () =>
                  import('./images/image-upgrade-tab').then((m) => m.ImageUpgradeTab),
                title: 'Upgrade · Image · dctri',
                data: { runtime: true },
              },
            ],
          },
          {
            path: 'containers',
            loadComponent: () =>
              import('./containers/containers-page').then((m) => m.ContainersPage),
            title: 'Containers · dctri',
            data: { runtime: true },
          },
          {
            path: 'scans',
            // Reads only the database, so no runtime banner (data.runtime unset).
            loadComponent: () => import('./scans/scans-page').then((m) => m.ScansPage),
            title: 'Scan queue · dctri',
          },
          {
            path: 'scans/history',
            // Before scans/:id, so "history" is never read as a scan id.
            // Reads only the database, so no runtime banner (data.runtime unset).
            loadComponent: () => import('./scans/scan-history-page').then((m) => m.ScanHistoryPage),
            title: 'Scan history · dctri',
          },
          {
            path: 'scans/compare',
            // Before scans/:id, so "compare" is never read as a scan id.
            // Reads only the database, so no runtime banner (data.runtime unset).
            loadComponent: () => import('./scans/scan-compare-page').then((m) => m.ScanComparePage),
            title: 'Compare scans · dctri',
          },
          {
            path: 'scans/:id',
            // Reads only the database, so no runtime banner (data.runtime unset).
            loadComponent: () => import('./scans/scan-result-page').then((m) => m.ScanResultPage),
            title: 'Scan result · dctri',
          },
          {
            path: 'schedules',
            // Admin only. Reads only the database, so no runtime banner (data.runtime unset).
            loadComponent: () => import('./schedules/schedules-page').then((m) => m.SchedulesPage),
            canActivate: [adminGuard],
            title: 'Schedules · dctri',
          },
          {
            path: 'users',
            // Admin only, and it needs MatDialog: keep it out of the initial bundle.
            loadComponent: () => import('./users/users-page').then((m) => m.UsersPage),
            canActivate: [adminGuard],
            title: 'Users · dctri',
          },
          {
            path: 'settings',
            loadComponent: () => import('./settings/settings-page').then((m) => m.SettingsPage),
            title: 'Settings · dctri',
            children: [
              { path: '', pathMatch: 'full', redirectTo: 'password' },
              {
                path: 'password',
                loadComponent: () =>
                  import('./settings/password-settings-page').then((m) => m.PasswordSettingsPage),
                title: 'Password · Settings · dctri',
              },
              {
                path: 'backup',
                loadComponent: () =>
                  import('./settings/backup-settings-page').then((m) => m.BackupSettingsPage),
                canActivate: [adminGuard],
                title: 'Backup · Settings · dctri',
              },
              {
                path: 'about',
                loadComponent: () =>
                  import('./settings/about-settings-page').then((m) => m.AboutSettingsPage),
                title: 'About · Settings · dctri',
              },
            ],
          },
        ],
      },
    ],
  },
  { path: '**', redirectTo: '' },
];
