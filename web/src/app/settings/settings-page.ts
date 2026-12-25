import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';

import { AuthService } from '../core/auth/auth.service';

/**
 * Settings layout: heading, one link per section, and the section's page.
 * Sections are routes, so the strip is links (aria-current), not ARIA tabs.
 * Backup (story 024) is only for the admin; its route has the guard.
 */
@Component({
  selector: 'app-settings-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterOutlet, RouterLink, RouterLinkActive],
  templateUrl: './settings-page.html',
  styleUrl: './settings-page.scss',
})
export class SettingsPage {
  protected readonly user = inject(AuthService).user;
}
