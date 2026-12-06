import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';

import { AuthService } from '../core/auth/auth.service';
import { safeReturnUrl } from '../core/auth/return-url';
import { Banner } from '../shared/banner/banner';
import { CenteredCardLayout } from '../shared/centered-card-layout/centered-card-layout';
import { ChangePasswordForm } from '../shared/change-password-form/change-password-form';

/** First sign-in for an account the admin created: replace the initial password. */
@Component({
  selector: 'app-change-password-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [CenteredCardLayout, ChangePasswordForm, Banner],
  templateUrl: './change-password-page.html',
  styleUrl: './change-password-page.scss',
})
export class ChangePasswordPage {
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);

  readonly user = this.auth.user;
  readonly loggingOut = signal(false);
  readonly logoutError = signal<'unreachable' | 'server' | null>(null);

  onChanged(): void {
    this.auth.passwordChanged();
    void this.router.navigateByUrl(
      safeReturnUrl(this.route.snapshot.queryParamMap.get('returnUrl')),
      { replaceUrl: true },
    );
  }

  logout(): void {
    if (this.loggingOut()) return;
    this.loggingOut.set(true);
    this.logoutError.set(null);
    this.auth.logout().subscribe((result) => {
      this.loggingOut.set(false);
      if (result.kind === 'ok') {
        void this.router.navigateByUrl('/login?reason=signed-out', { replaceUrl: true });
      } else {
        this.logoutError.set(result.reason);
      }
    });
  }
}
