import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { MAT_DIALOG_DATA } from '@angular/material/dialog';
import { map } from 'rxjs';

import { DeleteScanResult, ScanJob } from '../core/scans/scans.model';
import { ScansService } from '../core/scans/scans.service';
import { BulkDelete, DeleteOutcome } from '../shared/bulk-delete/bulk-delete';
import { BulkDeleteFrame } from '../shared/bulk-delete/bulk-delete-frame';

export interface ScanToDelete {
  scan: ScanJob;
  /** The image as the queue names it: its tag, or a short id. */
  label: string;
  /** When it was queued, as the queue shows it. */
  queued: string;
}

export interface DeleteScansDialogData {
  scans: ScanToDelete[];
}

/** Deletes the queued and finished scans ticked on the Scan queue. */
@Component({
  selector: 'app-delete-scans-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [BulkDeleteFrame],
  templateUrl: './delete-scans-dialog.html',
  styleUrl: '../shared/bulk-delete/bulk-delete.scss',
})
export class DeleteScansDialog {
  private readonly service = inject(ScansService);
  protected readonly scans = inject<DeleteScansDialogData>(MAT_DIALOG_DATA).scans;
  protected readonly queued = this.scans.filter((s) => s.scan.status === 'queued').length;
  protected readonly finished = this.scans.length - this.queued;
  protected readonly heading = `Delete ${this.scans.length} ${this.scans.length === 1 ? 'scan' : 'scans'}?`;
  readonly run = new BulkDelete<ScanToDelete>((s) =>
    this.service.delete(s.scan.id).pipe(map(outcome)),
  );
  protected readonly label = (s: ScanToDelete) => s.label;
}

function outcome(r: DeleteScanResult): DeleteOutcome {
  switch (r.kind) {
    case 'ok':
    case 'not-found': // deleted meanwhile, e.g. from another tab
      return { kind: 'deleted' };
    case 'running':
      return { kind: 'skipped', why: 'it has started; delete it once it finishes' };
    case 'failed':
      return { kind: 'lost', reason: r.reason };
  }
}
