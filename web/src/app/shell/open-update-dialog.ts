import { Injector } from '@angular/core';
import { MatDialog, MatDialogRef } from '@angular/material/dialog';

import { UpdateDialog } from './update-dialog';

/** Loaded on demand: the shell is in the initial bundle, MatDialog isn't. */
export function openUpdateDialog(injector: Injector): MatDialogRef<UpdateDialog> {
  return injector.get(MatDialog).open(UpdateDialog, {
    ariaLabelledBy: 'update-title',
    width: '480px',
    maxWidth: 'calc(100vw - 32px)',
    maxHeight: 'calc(100vh - 32px)',
  });
}
