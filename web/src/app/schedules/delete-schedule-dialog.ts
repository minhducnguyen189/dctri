import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';

import { Schedule } from '../core/schedules/schedules.model';
import { SchedulesService } from '../core/schedules/schedules.service';
import { Banner } from '../shared/banner/banner';

export interface DeleteScheduleDialogData {
  schedule: Schedule;
}

/** 'gone' means the schedule had already been deleted (404), e.g. from another tab. */
export type DeleteScheduleDialogResult = 'deleted' | 'gone' | undefined;

export type DeleteScheduleState =
  { kind: 'confirm' } | { kind: 'deleting' } | { kind: 'error'; reason: 'unreachable' | 'server' };

/** Opened from a Schedules row. Closes with 'deleted' / 'gone', or undefined on Cancel/Esc. */
@Component({
  selector: 'app-delete-schedule-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, MatButton],
  templateUrl: './delete-schedule-dialog.html',
  styleUrl: './delete-schedule-dialog.scss',
})
export class DeleteScheduleDialog {
  private readonly schedules = inject(SchedulesService);
  private readonly ref =
    inject<MatDialogRef<DeleteScheduleDialog, DeleteScheduleDialogResult>>(MatDialogRef);
  readonly schedule = inject<DeleteScheduleDialogData>(MAT_DIALOG_DATA).schedule;

  readonly state = signal<DeleteScheduleState>({ kind: 'confirm' });

  cancel(): void {
    if (this.state().kind !== 'deleting') this.ref.close();
  }

  confirm(): void {
    if (this.state().kind === 'deleting') return;
    this.state.set({ kind: 'deleting' });
    this.ref.disableClose = true;
    this.schedules.delete(this.schedule.id).subscribe((result) => {
      this.ref.disableClose = false;
      switch (result.kind) {
        case 'ok':
          this.ref.close('deleted');
          return;
        case 'not-found':
          this.ref.close('gone');
          return;
        case 'unreachable':
          this.state.set({ kind: 'error', reason: 'unreachable' });
          return;
        case 'server-error':
          this.state.set({ kind: 'error', reason: 'server' });
          return;
      }
    });
  }
}
