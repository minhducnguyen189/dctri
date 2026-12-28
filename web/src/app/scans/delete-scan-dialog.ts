import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';

import { ScanJob } from '../core/scans/scans.model';
import { ScansService } from '../core/scans/scans.service';
import { Banner } from '../shared/banner/banner';

export interface DeleteScanDialogData {
  scan: ScanJob;
  /** The image as the queue names it: its tag, or a short id. */
  label: string;
}

/**
 * 'gone' means the scan had already been deleted (404), e.g. from another tab;
 * 'running' means it started before the delete (409), so it was kept.
 */
export type DeleteScanDialogResult = 'deleted' | 'gone' | 'running' | undefined;

export type DeleteScanState =
  { kind: 'confirm' } | { kind: 'deleting' } | { kind: 'error'; reason: 'unreachable' | 'server' };

/** Opened from a Scan queue row. Closes with a result, or undefined on Cancel/Esc. */
@Component({
  selector: 'app-delete-scan-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, MatButton],
  templateUrl: './delete-scan-dialog.html',
  styleUrl: './delete-scan-dialog.scss',
})
export class DeleteScanDialog {
  private readonly scans = inject(ScansService);
  private readonly ref =
    inject<MatDialogRef<DeleteScanDialog, DeleteScanDialogResult>>(MatDialogRef);
  private readonly data = inject<DeleteScanDialogData>(MAT_DIALOG_DATA);
  readonly label = this.data.label;
  readonly queued = this.data.scan.status === 'queued';

  readonly state = signal<DeleteScanState>({ kind: 'confirm' });

  cancel(): void {
    if (this.state().kind !== 'deleting') this.ref.close();
  }

  confirm(): void {
    if (this.state().kind === 'deleting') return;
    this.state.set({ kind: 'deleting' });
    this.ref.disableClose = true;
    this.scans.delete(this.data.scan.id).subscribe((result) => {
      this.ref.disableClose = false;
      switch (result.kind) {
        case 'ok':
          this.ref.close('deleted');
          return;
        case 'not-found':
          this.ref.close('gone');
          return;
        case 'running':
          this.ref.close('running');
          return;
        case 'failed':
          this.state.set({ kind: 'error', reason: result.reason });
          return;
      }
    });
  }
}
