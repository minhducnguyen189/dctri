import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { MatButton } from '@angular/material/button';
import { Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';

import { AuthService } from '../core/auth/auth.service';
import { Banner } from '../shared/banner/banner';

export type LogoutState = 'idle' | 'busy' | 'failed-unreachable' | 'failed-server';

/** Signed-in layout: sidebar navigation, top bar with the user and Log out, page outlet. */
@Component({
  selector: 'app-shell',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterOutlet, RouterLink, RouterLinkActive, MatButton, Banner],
  templateUrl: './app-shell.html',
  styleUrl: './app-shell.scss',
})
export class AppShell {
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);

  readonly user = this.auth.user;
  readonly logoutState = signal<LogoutState>('idle');

  logout(): void {
    if (this.logoutState() === 'busy') return;
    this.logoutState.set('busy');
    this.auth.logout().subscribe((result) => {
      if (result.kind === 'ok') {
        void this.router.navigateByUrl('/login?reason=signed-out', { replaceUrl: true });
        return;
      }
      this.logoutState.set(
        result.reason === 'unreachable' ? 'failed-unreachable' : 'failed-server',
      );
    });
  }

  /** A failed-logout banner goes away once the user moves on. */
  onActivate(): void {
    if (this.logoutState().startsWith('failed')) this.logoutState.set('idle');
  }
}
