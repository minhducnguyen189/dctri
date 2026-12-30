import { DatePipe } from '@angular/common';
import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MatDialog } from '@angular/material/dialog';

import { AuthService } from '../core/auth/auth.service';
import { UserRow } from '../core/users/users.model';
import { UsersService } from '../core/users/users.service';
import { Banner } from '../shared/banner/banner';
import { StatusChip } from '../shared/status-chip/status-chip';
import { matchesQuery } from '../shared/table-search/matches-query';
import { TableSearch } from '../shared/table-search/table-search';
import { CreateUserDialog } from './create-user-dialog';
import {
  DeleteUserDialog,
  DeleteUserDialogData,
  DeleteUserDialogResult,
} from './delete-user-dialog';

export type UsersState =
  | { kind: 'loading' }
  | { kind: 'content'; users: UserRow[] }
  | { kind: 'error'; reason: 'unreachable' | 'server' };

/** The banner above the table after a create or delete. */
export type Notice = { kind: 'created' | 'deleted' | 'gone'; username: string };

/** Admin only: every account, Create user, and Delete on every row but the admin's own. */
@Component({
  selector: 'app-users-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [DatePipe, MatButton, Banner, StatusChip, TableSearch],
  templateUrl: './users-page.html',
  styleUrl: './users-page.scss',
})
export class UsersPage implements AfterViewInit {
  private readonly users = inject(UsersService);
  private readonly dialog = inject(MatDialog);
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');

  readonly state = signal<UsersState>({ kind: 'loading' });
  readonly query = signal('');
  readonly rows = computed(() => {
    const s = this.state();
    return s.kind === 'content'
      ? s.users.filter((u) => matchesQuery(this.query(), u.username))
      : [];
  });
  /** Kept apart from state, so it survives a failed reload. */
  readonly notice = signal<Notice | null>(null);
  /** The signed-in admin; their own row can't be deleted. */
  readonly me = inject(AuthService).user;

  constructor() {
    this.load();
  }

  /** Move focus to the page heading after navigation, as the other pages do. */
  ngAfterViewInit(): void {
    this.heading().nativeElement.focus();
  }

  load(): void {
    this.state.set({ kind: 'loading' });
    this.users
      .list()
      .subscribe((r) =>
        this.state.set(
          r.kind === 'ok'
            ? { kind: 'content', users: r.users }
            : { kind: 'error', reason: r.reason },
        ),
      );
  }

  openCreate(): void {
    this.notice.set(null);
    this.dialog
      .open<CreateUserDialog, void, UserRow | undefined>(CreateUserDialog, {
        autoFocus: 'first-tabbable',
        restoreFocus: true,
        ariaLabelledBy: 'create-user-title',
        width: '460px',
        maxWidth: 'calc(100vw - 32px)',
      })
      .afterClosed()
      .subscribe((user) => {
        if (!user) return;
        this.notice.set({ kind: 'created', username: user.username });
        this.query.set(''); // it could hide the new user
        this.load();
      });
  }

  /**
   * The row that opened the dialog is gone after a delete, so focus goes to
   * the heading then; on Cancel it goes back to the row's Delete button.
   */
  openDelete(user: UserRow, trigger: HTMLElement): void {
    this.notice.set(null);
    this.dialog
      .open<DeleteUserDialog, DeleteUserDialogData, DeleteUserDialogResult>(DeleteUserDialog, {
        data: { user },
        role: 'alertdialog',
        autoFocus: 'first-tabbable',
        restoreFocus: false,
        ariaLabelledBy: 'delete-user-title',
        width: '460px',
        maxWidth: 'calc(100vw - 32px)',
      })
      .afterClosed()
      .subscribe((result) => {
        if (!result) {
          trigger.focus();
          return;
        }
        this.notice.set({ kind: result, username: user.username });
        this.heading().nativeElement.focus();
        this.load();
      });
  }
}
