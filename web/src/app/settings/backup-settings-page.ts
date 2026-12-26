import { DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  inject,
  signal,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { MatButton } from '@angular/material/button';

import { BackupFailure } from '../core/backup/backup.model';
import { BackupService } from '../core/backup/backup.service';
import { formatSize } from '../images/image-rows';
import { Banner } from '../shared/banner/banner';
import { RestoreLauncher } from '../shared/restore-dialog/restore-launcher';

type State =
  | { kind: 'ready' }
  | { kind: 'preparing' }
  | { kind: 'done'; filename: string; size: number }
  | { kind: 'failed'; reason: BackupFailure };

/** Some browsers read the object URL only after the click that starts the download. */
const REVOKE_AFTER_MS = 60_000;

/** Settings → Backup: the admin downloads dctri's data as one file, or restores one. */
@Component({
  selector: 'app-backup-settings-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, MatButton],
  templateUrl: './backup-settings-page.html',
  styleUrl: './backup-settings-page.scss',
})
export class BackupSettingsPage {
  private readonly backups = inject(BackupService);
  private readonly destroyRef = inject(DestroyRef);
  private readonly document = inject(DOCUMENT);
  private readonly launcher = inject(RestoreLauncher);

  protected readonly state = signal<State>({ kind: 'ready' });
  protected readonly preparing = computed(() => this.state().kind === 'preparing');
  protected readonly formatSize = formatSize;

  /** Leaving the page cancels the backup. */
  download(): void {
    if (this.preparing()) return;
    this.state.set({ kind: 'preparing' });
    this.backups
      .download()
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe((r) => {
        if (r.kind === 'failed') {
          this.state.set(r);
          return;
        }
        this.save(r.file, r.filename);
        this.state.set({ kind: 'done', filename: r.filename, size: r.file.size });
      });
  }

  restore(): void {
    void this.launcher.open('settings');
  }

  private save(file: Blob, filename: string): void {
    const url = URL.createObjectURL(file);
    const link = this.document.createElement('a');
    link.href = url;
    link.download = filename;
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), REVOKE_AFTER_MS);
  }
}
