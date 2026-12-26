import { Injector } from '@angular/core';
import { MatDialog, MatDialogRef } from '@angular/material/dialog';

import { RestoreSource } from '../../core/backup/restore.model';
import { RestoreDialog, RestoreDialogData, RestoreDialogResult } from './restore-dialog';

export function openRestoreDialog(
  injector: Injector,
  source: RestoreSource,
): MatDialogRef<RestoreDialog, RestoreDialogResult> {
  return injector
    .get(MatDialog)
    .open<RestoreDialog, RestoreDialogData, RestoreDialogResult>(RestoreDialog, {
      data: { source },
      autoFocus: '.next',
      ariaLabelledBy: 'restore-title',
      width: '480px',
      maxWidth: 'calc(100vw - 32px)',
      maxHeight: 'calc(100vh - 32px)',
    });
}
