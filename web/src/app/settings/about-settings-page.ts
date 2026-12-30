import {
  ChangeDetectionStrategy,
  Component,
  Injector,
  computed,
  inject,
  signal,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { MatButton } from '@angular/material/button';
import { interval } from 'rxjs';

import { AuthService } from '../core/auth/auth.service';
import { CheckProblem } from '../core/update/update.model';
import { UpdateService } from '../core/update/update.service';
import { relativeTime } from '../scans/scan-time';
import { Banner } from '../shared/banner/banner';

/**
 * Settings → About: the running version. The admin can look for a new one now;
 * the update dialog installs it.
 */
@Component({
  selector: 'app-about-settings-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, MatButton],
  templateUrl: './about-settings-page.html',
  styleUrl: './about-settings-page.scss',
})
export class AboutSettingsPage {
  private readonly updates = inject(UpdateService);
  private readonly injector = inject(Injector);
  private readonly now = signal(new Date());

  protected readonly user = inject(AuthService).user;
  protected readonly info = this.updates.info;
  protected readonly checking = signal(false);
  /** How the last check from this page ended; undefined before it has. */
  protected readonly outcome = signal<CheckProblem | null | undefined>(undefined);
  protected readonly checked = computed(() => {
    const at = this.info()?.checkedAt;
    return at ? `Last checked ${relativeTime(at, this.now())}` : 'Not checked yet';
  });

  constructor() {
    interval(60_000)
      .pipe(takeUntilDestroyed())
      .subscribe(() => this.now.set(new Date()));
  }

  /** Goes on when the user leaves the page: the sidebar shows a new version too. */
  check(): void {
    if (this.checking()) return;
    this.checking.set(true);
    this.outcome.set(undefined);
    this.updates.check().subscribe((problem) => {
      this.now.set(new Date());
      this.checking.set(false);
      this.outcome.set(problem);
    });
  }

  async view(): Promise<void> {
    const { openUpdateDialog } = await import('../shell/open-update-dialog');
    openUpdateDialog(this.injector);
  }
}
