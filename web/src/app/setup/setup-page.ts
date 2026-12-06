import { ChangeDetectionStrategy, Component, ElementRef, inject, signal } from '@angular/core';
import { AbstractControl, FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { MatButton } from '@angular/material/button';
import { Router } from '@angular/router';

import { AuthService } from '../core/auth/auth.service';
import { FieldErrors, SetupRequest } from '../core/setup/setup.model';
import { SetupService } from '../core/setup/setup.service';
import { Banner } from '../shared/banner/banner';
import { CenteredCardLayout } from '../shared/centered-card-layout/centered-card-layout';
import { FieldControl, FormField } from '../shared/form-field/form-field';
import { codePointLength, passwordsMatch, usernameValidator } from './setup-validators';

/** Messages shared with the server (internal/auth/validate.go). */
export const MESSAGES = {
  usernameRequired: 'Enter a username',
  usernameInvalid: 'Use 3–32 letters, numbers, dots, dashes or underscores',
  passwordRequired: 'Enter a password',
  passwordTooShort: 'Password must be at least 12 characters',
  passwordTooLong: 'Password must be at most 256 characters',
  confirmRequired: 'Confirm the password',
  confirmMismatch: 'Passwords do not match',
} as const;

type Field = 'username' | 'password' | 'confirm';
const FIELD_ORDER: Field[] = ['username', 'password', 'confirm'];
const SERVER_FIELD: Record<keyof SetupRequest, Field> = {
  username: 'username',
  password: 'password',
  passwordConfirm: 'confirm',
};

export type SetupPageState = { kind: 'idle' } | { kind: 'submitting' } | { kind: 'error'; reason: 'unreachable' | 'server' };

@Component({
  selector: 'app-setup-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, CenteredCardLayout, FormField, FieldControl, Banner, MatButton],
  templateUrl: './setup-page.html',
  styleUrl: './setup-page.scss',
})
export class SetupPage {
  private readonly setup = inject(SetupService);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  readonly form = new FormGroup(
    {
      username: new FormControl('', { nonNullable: true, validators: [usernameValidator] }),
      password: new FormControl('', { nonNullable: true, validators: [Validators.required, codePointLength(12, 256)] }),
      confirm: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    },
    { validators: passwordsMatch('password', 'confirm') },
  );

  readonly state = signal<SetupPageState>({ kind: 'idle' });
  readonly submitted = signal(false);
  readonly reveal = signal<Record<'password' | 'confirm', boolean>>({ password: false, confirm: false });

  /** The message to show under a field, or null. Shown once touched or after a submit attempt. */
  errorFor(field: Field): string | null {
    const c = this.form.controls[field];
    if (!c.touched && !this.submitted()) return null;
    return messageFor(field, c, this.form.hasError('passwordsMatch'));
  }

  toggleReveal(field: 'password' | 'confirm'): void {
    this.reveal.update((r) => ({ ...r, [field]: !r[field] }));
  }

  submit(): void {
    if (this.state().kind === 'submitting') return;
    this.submitted.set(true);
    if (this.firstInvalid()) {
      this.form.markAllAsTouched();
      this.focusFirstInvalid();
      return;
    }
    this.state.set({ kind: 'submitting' });
    const { username, password, confirm } = this.form.getRawValue();
    this.setup.submit({ username: username.trim(), password, passwordConfirm: confirm }).subscribe((result) => {
      switch (result.kind) {
        case 'created':
          this.setup.markDone();
          this.auth.reset(); // the setup response set a session cookie
          void this.router.navigateByUrl('/', { replaceUrl: true });
          return;
        case 'already-set-up':
          this.setup.markDone();
          void this.router.navigateByUrl('/login', { replaceUrl: true });
          return;
        case 'invalid':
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

  private applyServerErrors(fields: FieldErrors): void {
    for (const [key, msg] of Object.entries(fields)) {
      const field = SERVER_FIELD[key as keyof SetupRequest];
      if (field && msg) this.form.controls[field].setErrors({ server: msg });
    }
    this.form.markAllAsTouched();
    this.focusFirstInvalid();
  }

  private firstInvalid(): Field | undefined {
    return FIELD_ORDER.find((f) => messageFor(f, this.form.controls[f], this.form.hasError('passwordsMatch')) !== null);
  }

  private focusFirstInvalid(): void {
    const field = this.firstInvalid();
    if (field) this.host.nativeElement.querySelector<HTMLInputElement>(`#setup-${field}`)?.focus();
  }
}

function messageFor(field: Field, c: AbstractControl, mismatch: boolean): string | null {
  const server = c.getError('server') as string | null;
  if (server) return server;
  switch (field) {
    case 'username':
      if (c.hasError('required')) return MESSAGES.usernameRequired;
      if (c.hasError('username')) return MESSAGES.usernameInvalid;
      return null;
    case 'password':
      if (c.hasError('required')) return MESSAGES.passwordRequired;
      if (c.hasError('minCodePoints')) return MESSAGES.passwordTooShort;
      if (c.hasError('maxCodePoints')) return MESSAGES.passwordTooLong;
      return null;
    case 'confirm':
      if (c.hasError('required')) return MESSAGES.confirmRequired;
      if (mismatch) return MESSAGES.confirmMismatch;
      return null;
  }
}
