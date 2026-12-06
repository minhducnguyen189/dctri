import { ChangeDetectionStrategy, Component, ElementRef, inject, signal } from '@angular/core';
import {
  AbstractControl,
  FormControl,
  FormGroup,
  ReactiveFormsModule,
  Validators,
} from '@angular/forms';
import { MatButton } from '@angular/material/button';
import { MatDialogRef } from '@angular/material/dialog';

import { CreateUserFieldErrors, CreateUserRequest, UserRow } from '../core/users/users.model';
import { UsersService } from '../core/users/users.service';
import { Banner } from '../shared/banner/banner';
import { ACCOUNT_MESSAGES as M } from '../shared/form-field/account-messages';
import {
  codePointLength,
  passwordsMatch,
  usernameValidator,
} from '../shared/form-field/account-validators';
import { FieldControl, FormField } from '../shared/form-field/form-field';

type Field = 'username' | 'password' | 'confirm';
const FIELD_ORDER: Field[] = ['username', 'password', 'confirm'];
const SERVER_FIELD: Record<keyof CreateUserRequest, Field> = {
  username: 'username',
  password: 'password',
  passwordConfirm: 'confirm',
};

export type CreateUserState =
  { kind: 'idle' } | { kind: 'submitting' } | { kind: 'error'; reason: 'unreachable' | 'server' };

/** Opened from UsersPage. Closes with the created user, or undefined on Cancel/Esc. */
@Component({
  selector: 'app-create-user-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, FormField, FieldControl, Banner, MatButton],
  templateUrl: './create-user-dialog.html',
  styleUrl: './create-user-dialog.scss',
})
export class CreateUserDialog {
  private readonly users = inject(UsersService);
  private readonly ref = inject<MatDialogRef<CreateUserDialog, UserRow | undefined>>(MatDialogRef);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  readonly form = new FormGroup(
    {
      username: new FormControl('', { nonNullable: true, validators: [usernameValidator] }),
      password: new FormControl('', {
        nonNullable: true,
        validators: [Validators.required, codePointLength(12, 256)],
      }),
      confirm: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    },
    { validators: passwordsMatch('password', 'confirm') },
  );

  readonly state = signal<CreateUserState>({ kind: 'idle' });
  readonly submitted = signal(false);
  readonly reveal = signal<Record<'password' | 'confirm', boolean>>({
    password: false,
    confirm: false,
  });

  /** Message under a field, or null. Shown after a submit attempt; clears once the field is valid. */
  errorFor(field: Field): string | null {
    if (!this.submitted()) return null;
    return messageFor(field, this.form.controls[field], this.form.hasError('passwordsMatch'));
  }

  toggleReveal(field: 'password' | 'confirm'): void {
    this.reveal.update((r) => ({ ...r, [field]: !r[field] }));
  }

  cancel(): void {
    if (this.state().kind !== 'submitting') this.ref.close();
  }

  submit(): void {
    if (this.state().kind === 'submitting') return;
    this.submitted.set(true);
    const invalid = this.firstInvalid();
    if (invalid) {
      this.state.set({ kind: 'idle' });
      this.focus(invalid);
      return;
    }
    this.state.set({ kind: 'submitting' });
    this.ref.disableClose = true;
    const { username, password, confirm } = this.form.getRawValue();
    this.users
      .create({ username: username.trim(), password, passwordConfirm: confirm })
      .subscribe((result) => {
        this.ref.disableClose = false;
        switch (result.kind) {
          case 'ok':
            this.ref.close(result.user);
            return;
          case 'field-errors':
            this.state.set({ kind: 'idle' });
            this.applyServerErrors(result.fields);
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

  private applyServerErrors(fields: CreateUserFieldErrors): void {
    for (const [key, msg] of Object.entries(fields)) {
      const field = SERVER_FIELD[key as keyof CreateUserRequest];
      if (field && msg) this.form.controls[field].setErrors({ server: msg });
    }
    const first = this.firstInvalid();
    if (first) this.focus(first);
  }

  private firstInvalid(): Field | undefined {
    return FIELD_ORDER.find(
      (f) => messageFor(f, this.form.controls[f], this.form.hasError('passwordsMatch')) !== null,
    );
  }

  private focus(field: Field): void {
    queueMicrotask(() =>
      this.host.nativeElement.querySelector<HTMLInputElement>(`#cu-${field}`)?.focus(),
    );
  }
}

function messageFor(field: Field, c: AbstractControl, mismatch: boolean): string | null {
  const server = c.getError('server') as string | null;
  if (server) return server;
  switch (field) {
    case 'username':
      if (c.hasError('required')) return M.usernameRequired;
      if (c.hasError('username')) return M.usernameInvalid;
      return null;
    case 'password':
      if (c.hasError('required')) return M.passwordRequired;
      if (c.hasError('minCodePoints')) return M.passwordTooShort;
      if (c.hasError('maxCodePoints')) return M.passwordTooLong;
      return null;
    case 'confirm':
      if (c.hasError('required')) return M.confirmRequired;
      if (mismatch) return M.confirmMismatch;
      return null;
  }
}
