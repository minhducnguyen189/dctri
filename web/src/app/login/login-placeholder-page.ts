import { ChangeDetectionStrategy, Component } from '@angular/core';
import { MatButton } from '@angular/material/button';
import { RouterLink } from '@angular/router';

import { Banner } from '../shared/banner/banner';
import { CenteredCardLayout } from '../shared/centered-card-layout/centered-card-layout';

/** Stand-in for /login until story 003 adds the sign-in form. */
@Component({
  selector: 'app-login-placeholder-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [CenteredCardLayout, Banner, MatButton, RouterLink],
  template: `
    <app-centered-card-layout label="Sign in">
      <h1>Sign in</h1>
      <p class="muted">The admin account is already set up.</p>
      <app-banner tone="info">Sign-in isn’t available in this build yet. It arrives in the next update.</app-banner>
      <div class="foot">
        <a matButton routerLink="/" class="back">Back to status</a>
      </div>
    </app-centered-card-layout>
  `,
  styles: `
    h1 { margin: 0 0 4px; font-size: 24px; font-weight: 800; letter-spacing: -0.01em; line-height: 1.25; }
    p { margin: 6px 0; }
    .muted { color: var(--muted); }
    .foot { margin-top: 18px; padding-top: 12px; border-top: 1.5px dashed var(--line); }
    .back { --mat-button-text-label-text-color: var(--ink); min-height: 44px; font-weight: 800; outline: 1.5px dashed var(--stitch); outline-offset: -4px; border-radius: 12px; }
  `,
})
export class LoginPlaceholderPage {}
