import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  inject,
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
import { ActivatedRoute, Router } from '@angular/router';

import {
  AccountService,
  ChangePasswordFieldErrors,
  ChangePasswordRequest,
} from '../core/account/account.service';
import { AuthService } from '../core/auth/auth.service';
import { safeReturnUrl } from '../core/auth/return-url';
import { Banner } from '../shared/banner/banner';
import { CenteredCardLayout } from '../shared/centered-card-layout/centered-card-layout';
import { ACCOUNT_MESSAGES as M } from '../shared/form-field/account-messages';
import { codePointLength, passwordsMatch } from '../shared/form-field/account-validators';
import { FieldControl, FormField } from '../shared/form-field/form-field';

type Field = 'current' | 'next' | 'confirm';
const FIELD_ORDER: Field[] = ['current', 'next', 'confirm'];
const SERVER_FIELD: Record<keyof ChangePasswordRequest, Field> = {
  currentPassword: 'current',
  newPassword: 'next',
  newPasswordConfirm: 'confirm',
};

export type ChangePasswordPageState =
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

/** First sign-in for an account the admin created: replace the initial password. */
@Component({
  selector: 'app-change-password-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, CenteredCardLayout, FormField, FieldControl, Banner, MatButton],
  templateUrl: './change-password-page.html',
  styleUrl: './change-password-page.scss',
})
export class ChangePasswordPage implements AfterViewInit {
  private readonly account = inject(AccountService);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  readonly user = this.auth.user;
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

  readonly state = signal<ChangePasswordPageState>({ kind: 'idle' });
  readonly submitted = signal(false);
  readonly reveal = signal<Record<Field, boolean>>({ current: false, next: false, confirm: false });
  readonly loggingOut = signal(false);

  ngAfterViewInit(): void {
    this.focus('current');
  }

  /** Message under a field, or null. Shown after a submit attempt; clears once the field is valid. */
  errorFor(field: Field): string | null {
    if (!this.submitted()) return null;
    return this.messageFor(field);
  }

  toggleReveal(field: Field): void {
    this.reveal.update((r) => ({ ...r, [field]: !r[field] }));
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
    const { current, next, confirm } = this.form.getRawValue();
    this.account
      .changePassword({ currentPassword: current, newPassword: next, newPasswordConfirm: confirm })
      .subscribe((result) => {
        switch (result.kind) {
          case 'ok':
            this.auth.passwordChanged();
            void this.router.navigateByUrl(
              safeReturnUrl(this.route.snapshot.queryParamMap.get('returnUrl')),
              {
                replaceUrl: true,
              },
            );
            return;
          case 'field-errors':
            this.state.set({ kind: 'idle' });
            this.applyServerErrors(result.fields);
            return;
          case 'locked':
            this.form.controls.current.reset('');
            this.submitted.set(false);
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

  logout(): void {
    if (this.loggingOut()) return;
    this.loggingOut.set(true);
    this.auth.logout().subscribe((result) => {
      this.loggingOut.set(false);
      if (result.kind === 'ok') {
        void this.router.navigateByUrl('/login?reason=signed-out', { replaceUrl: true });
      } else {
        this.state.set({ kind: 'error', reason: result.reason });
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
