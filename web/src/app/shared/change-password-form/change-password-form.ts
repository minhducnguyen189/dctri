import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  booleanAttribute,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
import {
  AbstractControl,
  FormControl,
  FormGroup,
  ReactiveFormsModule,
  ValidationErrors,
  Validators,
} from '@angular/forms';
import { MatButton } from '@angular/material/button';

import {
  AccountService,
  ChangePasswordFieldErrors,
  ChangePasswordRequest,
} from '../../core/account/account.service';
import { Banner } from '../banner/banner';
import { ACCOUNT_MESSAGES as M } from '../form-field/account-messages';
import { codePointLength, passwordsMatch } from '../form-field/account-validators';
import { FieldControl, FormField } from '../form-field/form-field';

type Field = 'current' | 'next' | 'confirm';
const FIELD_ORDER: Field[] = ['current', 'next', 'confirm'];
const SERVER_FIELD: Record<keyof ChangePasswordRequest, Field> = {
  currentPassword: 'current',
  newPassword: 'next',
  newPasswordConfirm: 'confirm',
};
const HIDDEN: Record<Field, boolean> = { current: false, next: false, confirm: false };

export type ChangePasswordFormState =
  | { kind: 'idle' }
  | { kind: 'submitting' }
  | { kind: 'locked'; minutes: number }
  | { kind: 'error'; reason: 'unreachable' | 'server' };

/** Group validator: the new password must differ from the current one. */
const differsFromCurrent = (g: AbstractControl): ValidationErrors | null => {
  const cur = g.get('current')?.value as string;
  const next = g.get('next')?.value as string;
  return cur && next && cur === next ? { sameAsCurrent: true } : null;
};

/**
 * Current / new / confirm password form for the signed-in user, posting to
 * POST /api/me/password. It shows its own field errors and lockout / server
 * banners; the host page decides what happens after a change.
 * Used by the forced first-login page and Settings → Password.
 */
@Component({
  selector: 'app-change-password-form',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, FormField, FieldControl, Banner, MatButton],
  templateUrl: './change-password-form.html',
  styleUrl: './change-password-form.scss',
})
export class ChangePasswordForm implements AfterViewInit {
  private readonly account = inject(AccountService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  /** Text of the submit button. */
  readonly submitLabel = input.required<string>();
  /** Stretch the submit button to the form's width (card layouts); otherwise it fits its label. */
  readonly fullWidthSubmit = input(false, { transform: booleanAttribute });

  /** A submit passed client validation and the request is on its way. */
  readonly submitted = output<void>();
  /** The server accepted the new password (204). */
  readonly changed = output<void>();

  readonly form = new FormGroup(
    {
      current: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
      next: new FormControl('', {
        nonNullable: true,
        validators: [Validators.required, codePointLength(12, 256)],
      }),
      confirm: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    },
    { validators: [passwordsMatch('next', 'confirm'), differsFromCurrent] },
  );

  readonly state = signal<ChangePasswordFormState>({ kind: 'idle' });
  /** A submit was attempted: from then on field errors show. */
  readonly attempted = signal(false);
  readonly reveal = signal<Record<Field, boolean>>(HIDDEN);

  ngAfterViewInit(): void {
    this.focus('current');
  }

  /** Back to a blank form: values, errors, banners and reveal toggles. */
  reset(): void {
    this.form.reset();
    this.attempted.set(false);
    this.reveal.set(HIDDEN);
    this.state.set({ kind: 'idle' });
  }

  /** Message under a field, or null. Shown after a submit attempt; clears once the field is valid. */
  errorFor(field: Field): string | null {
    if (!this.attempted()) return null;
    return this.messageFor(field);
  }

  toggleReveal(field: Field): void {
    this.reveal.update((r) => ({ ...r, [field]: !r[field] }));
  }

  submit(): void {
    if (this.state().kind === 'submitting') return;
    this.attempted.set(true);
    const invalid = this.firstInvalid();
    if (invalid) {
      this.state.set({ kind: 'idle' });
      this.focus(invalid);
      return;
    }
    this.state.set({ kind: 'submitting' });
    this.submitted.emit();
    const { current, next, confirm } = this.form.getRawValue();
    this.account
      .changePassword({ currentPassword: current, newPassword: next, newPasswordConfirm: confirm })
      .subscribe((result) => {
        switch (result.kind) {
          case 'ok':
            this.state.set({ kind: 'idle' });
            this.changed.emit();
            return;
          case 'field-errors':
            this.state.set({ kind: 'idle' });
            this.applyServerErrors(result.fields);
            return;
          case 'locked':
            this.form.controls.current.reset('');
            this.attempted.set(false);
            this.state.set({
              kind: 'locked',
              minutes: Math.max(1, Math.ceil(result.retryAfterSec / 60)),
            });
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

  private applyServerErrors(fields: ChangePasswordFieldErrors): void {
    for (const [key, msg] of Object.entries(fields)) {
      const field = SERVER_FIELD[key as keyof ChangePasswordRequest];
      if (!field || !msg) continue;
      if (field === 'current' && msg === M.currentWrong) {
        // Clear the wrong value; keep the message until the user types again.
        this.form.controls.current.setValue('');
      }
      this.form.controls[field].setErrors({ server: msg });
    }
    const first = this.firstInvalid();
    if (first) this.focus(first);
  }

  private messageFor(field: Field): string | null {
    const c = this.form.controls[field];
    const server = c.getError('server') as string | null;
    if (server) return server;
    switch (field) {
      case 'current':
        return c.hasError('required') ? M.currentRequired : null;
      case 'next':
        if (c.hasError('required')) return M.passwordRequired;
        if (c.hasError('minCodePoints')) return M.passwordTooShort;
        if (c.hasError('maxCodePoints')) return M.passwordTooLong;
        return this.form.hasError('sameAsCurrent') ? M.sameAsCurrent : null;
      case 'confirm':
        if (c.hasError('required')) return M.confirmRequired;
        return this.form.hasError('passwordsMatch') ? M.confirmMismatch : null;
    }
  }

  private firstInvalid(): Field | undefined {
    return FIELD_ORDER.find((f) => this.messageFor(f) !== null);
  }

  private focus(field: Field): void {
    queueMicrotask(() =>
      this.host.nativeElement.querySelector<HTMLInputElement>(`#cp-${field}`)?.focus(),
    );
  }
}
