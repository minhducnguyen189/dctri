import { AfterViewInit, ChangeDetectionStrategy, Component, ElementRef, inject, signal } from '@angular/core';
import { AbstractControl, FormControl, FormGroup, ReactiveFormsModule, ValidationErrors, Validators } from '@angular/forms';
import { MatButton } from '@angular/material/button';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';

import { LoginFieldErrors } from '../core/auth/auth.model';
import { AuthService } from '../core/auth/auth.service';
import { safeReturnUrl } from '../core/auth/return-url';
import { Banner } from '../shared/banner/banner';
import { CenteredCardLayout } from '../shared/centered-card-layout/centered-card-layout';
import { FieldControl, FormField } from '../shared/form-field/form-field';

/** Messages shared with the server (internal/auth/validate.go). */
export const LOGIN_MESSAGES = {
  usernameRequired: 'Enter a username',
  passwordRequired: 'Enter a password',
} as const;

type Field = 'username' | 'password';
const FIELD_ORDER: Field[] = ['username', 'password'];

export type LoginPageState =
  | { kind: 'idle' }
  | { kind: 'submitting' }
  | { kind: 'invalid' }
  | { kind: 'locked'; minutes: number }
  | { kind: 'error'; reason: 'unreachable' | 'server' };

export type LoginNotice = 'signed-out' | 'expired' | 'restored' | null;

const requiredTrimmed = (c: AbstractControl): ValidationErrors | null =>
  String(c.value ?? '').trim() === '' ? { required: true } : null;

@Component({
  selector: 'app-login-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, RouterLink, CenteredCardLayout, FormField, FieldControl, Banner, MatButton],
  templateUrl: './login-page.html',
  styleUrl: './login-page.scss',
})
export class LoginPage implements AfterViewInit {
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  readonly form = new FormGroup({
    username: new FormControl('', { nonNullable: true, validators: [requiredTrimmed] }),
    password: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
  });

  readonly state = signal<LoginPageState>({ kind: 'idle' });
  readonly submitted = signal(false);
  readonly reveal = signal(false);
  /** From ?reason=; cleared on the first submit. */
  readonly notice = signal<LoginNotice>(toNotice(this.route.snapshot.queryParamMap.get('reason')));

  ngAfterViewInit(): void {
    this.focus('username');
  }

  /** Message under a field, or null. Login shows errors only after a submit attempt. */
  errorFor(field: Field): string | null {
    if (!this.submitted()) return null;
    return messageFor(field, this.form.controls[field]);
  }

  toggleReveal(): void {
    this.reveal.update((r) => !r);
  }

  submit(): void {
    if (this.state().kind === 'submitting') return;
    this.submitted.set(true);
    this.notice.set(null);
    const invalid = this.firstInvalid();
    if (invalid) {
      this.state.set({ kind: 'idle' });
      this.form.markAllAsTouched();
      this.focus(invalid);
      return;
    }
    this.state.set({ kind: 'submitting' });
    const { username, password } = this.form.getRawValue();
    this.auth.login({ username: username.trim(), password }).subscribe((result) => {
      switch (result.kind) {
        case 'ok': {
          const target = safeReturnUrl(this.route.snapshot.queryParamMap.get('returnUrl'));
          if (result.user.mustChangePassword) {
            void this.router.navigate(['/change-password'], { queryParams: { returnUrl: target }, replaceUrl: true });
          } else {
            void this.router.navigateByUrl(target, { replaceUrl: true });
          }
          return;
        }
        case 'invalid':
          this.clearPassword();
          this.state.set({ kind: 'invalid' });
          this.focus('password');
          return;
        case 'locked':
          this.clearPassword();
          this.state.set({ kind: 'locked', minutes: Math.max(1, Math.ceil(result.retryAfterSec / 60)) });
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

  private clearPassword(): void {
    this.form.controls.password.reset('');
    // An emptied password after a rejected sign-in isn't a validation error.
    this.submitted.set(false);
  }

  private applyServerErrors(fields: LoginFieldErrors): void {
    for (const f of FIELD_ORDER) {
      const msg = fields[f];
      if (msg) this.form.controls[f].setErrors({ server: msg });
    }
    const first = this.firstInvalid();
    if (first) this.focus(first);
  }

  private firstInvalid(): Field | undefined {
    return FIELD_ORDER.find((f) => messageFor(f, this.form.controls[f]) !== null);
  }

  private focus(field: Field): void {
    queueMicrotask(() => this.host.nativeElement.querySelector<HTMLInputElement>(`#login-${field}`)?.focus());
  }
}

function toNotice(reason: string | null): LoginNotice {
  return reason === 'signed-out' || reason === 'expired' || reason === 'restored' ? reason : null;
}

function messageFor(field: Field, c: AbstractControl): string | null {
  const server = c.getError('server') as string | null;
  if (server) return server;
  if (c.hasError('required')) return field === 'username' ? LOGIN_MESSAGES.usernameRequired : LOGIN_MESSAGES.passwordRequired;
  return null;
}
