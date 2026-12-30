import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { MatButton } from '@angular/material/button';
import { NavigationEnd, Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { filter, map, tap } from 'rxjs';

import { AuthService } from '../core/auth/auth.service';
import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
import { SETUP_DOCS_URL, runtimeLabel } from '../core/runtime/runtime.model';
import { Banner } from '../shared/banner/banner';
import { StatusChip } from '../shared/status-chip/status-chip';
import { ThemeSwitch } from '../shared/theme-switch/theme-switch';

export type LogoutState = 'idle' | 'busy' | 'failed-unreachable' | 'failed-server';

/**
 * Signed-in layout: sidebar navigation, top bar with the host runtime, the theme
 * switch, the user and Log out, page outlet. Routes with data.runtime show the "Container runtime
 * not reachable" banner while the runtime is down.
 */
@Component({
  selector: 'app-shell',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterOutlet, RouterLink, RouterLinkActive, MatButton, Banner, StatusChip, ThemeSwitch],
  templateUrl: './app-shell.html',
  styleUrl: './app-shell.scss',
})
export class AppShell {
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);

  private readonly runtime = inject(RuntimeStatusService);

  readonly user = this.auth.user;
  readonly logoutState = signal<LogoutState>('idle');

  protected readonly docsUrl = SETUP_DOCS_URL;
  readonly runtimeState = this.runtime.state;
  readonly runtimeDown = computed(() => this.runtimeState().kind === 'down');
  readonly hostLabel = computed(() => {
    const s = this.runtimeState();
    return s.kind === 'up' ? runtimeLabel(s.info) : '';
  });
  /** The active route is a runtime page (data: { runtime: true }). */
  readonly runtimePage = toSignal(
    this.router.events.pipe(
      filter((e) => e instanceof NavigationEnd),
      map(() => this.isRuntimeRoute()),
      // Opening a runtime page checks the runtime again, so a runtime that
      // stopped since the last check shows the banner (story 007 AC 4, 5).
      tap((runtimePage) => runtimePage && this.runtime.check()),
    ),
    { initialValue: this.isRuntimeRoute() },
  );

  constructor() {
    this.runtime.check(); // the host label needs it on every page
  }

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

  private isRuntimeRoute(): boolean {
    let r = this.router.routerState.snapshot.root;
    while (r.firstChild) r = r.firstChild;
    return r.data['runtime'] === true;
  }

  /** A failed-logout banner goes away once the user moves on. */
  onActivate(): void {
    if (this.logoutState().startsWith('failed')) this.logoutState.set('idle');
  }
}
