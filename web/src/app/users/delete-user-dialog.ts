import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';

import { UserRow } from '../core/users/users.model';
import { UsersService } from '../core/users/users.service';
import { Banner } from '../shared/banner/banner';

export interface DeleteUserDialogData {
  user: UserRow;
}

/** 'gone' means the user had already been deleted (404), e.g. from another tab. */
export type DeleteUserDialogResult = 'deleted' | 'gone' | undefined;

export type DeleteUserState =
  | { kind: 'confirm' }
  | { kind: 'deleting' }
  | { kind: 'error'; reason: 'unreachable' | 'server' | 'self' };

/** Opened from a Users row. Closes with 'deleted' / 'gone', or undefined on Cancel/Esc. */
@Component({
  selector: 'app-delete-user-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, MatButton],
  templateUrl: './delete-user-dialog.html',
  styleUrl: './delete-user-dialog.scss',
})
export class DeleteUserDialog {
  private readonly users = inject(UsersService);
  private readonly ref =
    inject<MatDialogRef<DeleteUserDialog, DeleteUserDialogResult>>(MatDialogRef);
  readonly user = inject<DeleteUserDialogData>(MAT_DIALOG_DATA).user;

  readonly state = signal<DeleteUserState>({ kind: 'confirm' });

  cancel(): void {
    if (this.state().kind !== 'deleting') this.ref.close();
  }

  confirm(): void {
    if (this.state().kind === 'deleting') return;
    this.state.set({ kind: 'deleting' });
    this.ref.disableClose = true;
    this.users.delete(this.user.id).subscribe((result) => {
      this.ref.disableClose = false;
      switch (result.kind) {
        case 'ok':
          this.ref.close('deleted');
          return;
        case 'not-found':
          this.ref.close('gone');
          return;
        case 'self':
          this.state.set({ kind: 'error', reason: 'self' });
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
