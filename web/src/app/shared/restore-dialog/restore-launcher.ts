import { Injectable, Injector, inject } from '@angular/core';
import { Router } from '@angular/router';
import { firstValueFrom } from 'rxjs';

import { AuthService } from '../../core/auth/auth.service';
import { RestoreSource } from '../../core/backup/restore.model';
import { SetupService } from '../../core/setup/setup.service';

/**
 * Opens the restore dialog and goes to the sign-in page afterwards. The dialog
 * and MatDialog load on demand: the setup page is in the initial bundle.
 */
@Injectable({ providedIn: 'root' })
export class RestoreLauncher {
  private readonly auth = inject(AuthService);
  private readonly injector = inject(Injector);
  private readonly router = inject(Router);
  private readonly setup = inject(SetupService);

  async open(source: RestoreSource): Promise<void> {
    const { openRestoreDialog } = await import('./open-restore-dialog');
    const result = await firstValueFrom(openRestoreDialog(this.injector, source).afterClosed());
    if (!result) return;
    // Either way accounts exist now, and nobody is signed in here.
    this.setup.markDone();
    this.auth.signedOut();
    await this.router.navigateByUrl(result === 'restored' ? '/login?reason=restored' : '/login', {
      replaceUrl: true,
    });
  }
}
