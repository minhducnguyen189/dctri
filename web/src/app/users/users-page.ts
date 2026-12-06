import { DatePipe } from '@angular/common';
import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MatDialog } from '@angular/material/dialog';

import { UserRow } from '../core/users/users.model';
import { UsersService } from '../core/users/users.service';
import { Banner } from '../shared/banner/banner';
import { StatusChip } from '../shared/status-chip/status-chip';
import { CreateUserDialog } from './create-user-dialog';

export type UsersState =
  | { kind: 'loading' }
  | { kind: 'content'; users: UserRow[] }
  | { kind: 'error'; reason: 'unreachable' | 'server' };

/** Admin only: every account, and Create user. Story 005 adds Delete. */
@Component({
  selector: 'app-users-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [DatePipe, MatButton, Banner, StatusChip],
  templateUrl: './users-page.html',
  styleUrl: './users-page.scss',
})
export class UsersPage implements AfterViewInit {
  private readonly users = inject(UsersService);
  private readonly dialog = inject(MatDialog);
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');

  readonly state = signal<UsersState>({ kind: 'loading' });
  /** Username of the account just created, for the success banner. */
  readonly created = signal<string | null>(null);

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
    this.created.set(null);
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
        this.created.set(user.username);
        this.load();
      });
  }
}
