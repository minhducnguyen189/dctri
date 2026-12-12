import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';

import { ScanStatusService } from '../core/scans/scan-status.service';
import { EnqueueResult } from '../core/scans/scans.model';
import { Banner } from '../shared/banner/banner';

export interface ScanAllDialogData {
  /** Every tagged image id the page counted. */
  ids: string[];
}

/** ok or runtime-down; undefined on Cancel/Esc. Failures stay in the dialog. */
export type ScanAllDialogResult = Exclude<EnqueueResult, { kind: 'failed' }> | undefined;

export type ScanAllState =
  { kind: 'confirm' } | { kind: 'queuing' } | { kind: 'error'; reason: 'server' | 'unreachable' };

/** "Scan all images?" (story 011 AC 3). Queues exactly the ids it was opened with. */
@Component({
  selector: 'app-scan-all-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, MatButton],
  templateUrl: './scan-all-dialog.html',
  styleUrl: './scan-all-dialog.scss',
})
export class ScanAllDialog {
  private readonly status = inject(ScanStatusService);
  private readonly ref = inject<MatDialogRef<ScanAllDialog, ScanAllDialogResult>>(MatDialogRef);
  readonly ids = inject<ScanAllDialogData>(MAT_DIALOG_DATA).ids;
  readonly state = signal<ScanAllState>({ kind: 'confirm' });

  cancel(): void {
    if (this.state().kind !== 'queuing') this.ref.close();
  }

  confirm(): void {
    if (this.state().kind === 'queuing') return;
    this.state.set({ kind: 'queuing' });
    this.ref.disableClose = true;
    this.status.scan(this.ids).subscribe((r) => {
      this.ref.disableClose = false;
      if (r.kind === 'failed') this.state.set({ kind: 'error', reason: r.reason });
      else this.ref.close(r);
    });
  }
}
