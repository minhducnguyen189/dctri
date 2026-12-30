import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
} from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MatDialogRef } from '@angular/material/dialog';

import { AuthService } from '../core/auth/auth.service';
import { UPDATE_DOCS_URL, UpdateProblem, hasFailed, reasonText } from '../core/update/update.model';
import { UpdateService } from '../core/update/update.service';
import { Banner } from '../shared/banner/banner';

type View = 'available' | 'pulling' | 'replacing' | 'lost';

const BUSY = {
  scan: 'A scan is running.',
  evaluation: 'An evaluation is running.',
  pull: 'An image is being pulled.',
  upgrade: 'A container upgrade is running.',
} as const;

/** A new dctri version: what it is, and for the admin the update to it. */
@Component({
  selector: 'app-update-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, MatButton],
  templateUrl: './update-dialog.html',
  styleUrl: './update-dialog.scss',
})
export class UpdateDialog {
  private readonly updates = inject(UpdateService);
  private readonly ref = inject<MatDialogRef<UpdateDialog>>(MatDialogRef);

  protected readonly isAdmin = inject(AuthService).user()?.isAdmin === true;
  protected readonly docsUrl = UPDATE_DOCS_URL;
  protected readonly info = this.updates.info;
  protected readonly starting = signal(false);
  protected readonly problem = signal<UpdateProblem | null>(null);

  protected readonly view = computed<View>(() => {
    if (!this.updates.running()) return 'available';
    if (this.updates.lost()) return 'lost';
    const pulling = this.info()?.update?.step === 'pulling' && !this.updates.silent();
    return pulling ? 'pulling' : 'replacing';
  });
  protected readonly failed = computed(() => hasFailed(this.info()?.update));
  /** Percent downloaded; null until the size is known. */
  protected readonly percent = computed(() => {
    const p = this.info()?.update?.progress;
    return p && p.total > 0 ? Math.min(100, Math.floor((100 * p.current) / p.total)) : null;
  });
  protected readonly manual = computed(() => {
    const i = this.info();
    return i?.latest && this.isAdmin && !i.canUpdate ? reasonText(i.reason) : null;
  });
  protected readonly pinned = computed(() => this.info()?.reason === 'pinned');
  protected readonly problemText = computed(() => {
    const p = this.problem();
    switch (p?.kind) {
      case undefined:
        return null;
      case 'busy':
        return `${BUSY[p.what]} Try again when it has finished.`;
      case 'cannot':
        return reasonText(p.reason);
      case 'no-update':
        return 'dctri is already up to date.';
      case 'unreachable':
        return 'The server didn’t respond. Check that the dctri container is running, then try again.';
      case 'server':
        return 'Something went wrong on the server. Check the logs of the dctri container, then try again.';
    }
  });

  constructor() {
    effect(() => (this.ref.disableClose = this.view() === 'replacing'));
  }

  protected close(): void {
    this.ref.close();
  }

  protected start(): void {
    if (this.starting()) return;
    this.starting.set(true);
    this.problem.set(null);
    this.updates.start().subscribe((problem) => {
      this.starting.set(false);
      this.problem.set(problem);
    });
  }
}
