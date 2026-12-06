import { HttpHeaders, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';

import { PASSWORD_URL } from '../../core/account/account.service';
import { ACCOUNT_MESSAGES as M } from '../form-field/account-messages';
import { ChangePasswordForm } from './change-password-form';

describe('ChangePasswordForm', () => {
  let fixture: ComponentFixture<ChangePasswordForm>;
  let http: HttpTestingController;
  let el: HTMLElement;
  let changed: number;
  let submitted: number;

  async function create(fullWidth = false) {
    await TestBed.configureTestingModule({
      imports: [ChangePasswordForm],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    }).compileComponents();
    fixture = TestBed.createComponent(ChangePasswordForm);
    fixture.componentRef.setInput('submitLabel', 'Change password');
    fixture.componentRef.setInput('fullWidthSubmit', fullWidth);
    changed = 0;
    submitted = 0;
    fixture.componentInstance.changed.subscribe(() => changed++);
    fixture.componentInstance.submitted.subscribe(() => submitted++);
    http = TestBed.inject(HttpTestingController);
    el = fixture.nativeElement as HTMLElement;
    document.body.appendChild(el);
    await settle();
  }

  afterEach(() => {
    http.verify();
    el.remove();
  });

  async function settle() {
    fixture.detectChanges();
    await fixture.whenStable();
    await Promise.resolve();
  }

  const input = (f: string) => el.querySelector<HTMLInputElement>(`#cp-${f}`)!;
  const errorText = (f: string) => el.querySelector(`#cp-${f}-error`)?.textContent?.trim() ?? null;
  const submitButton = () => el.querySelector<HTMLButtonElement>('button[type="submit"]')!;
  const banner = () =>
    el.querySelector('app-banner')?.textContent?.replace(/\s+/g, ' ').trim() ?? null;

  async function type(f: string, value: string) {
    input(f).value = value;
    input(f).dispatchEvent(new Event('input'));
    await settle();
  }

  async function fill(cur = 'initial password', next = 'my own password', confirm = next) {
    await type('current', cur);
    await type('next', next);
    await type('confirm', confirm);
  }

  async function submit() {
    submitButton().click();
    await settle();
  }

  async function respond(
    status: number,
    body: object | null,
    headers: Record<string, string> = {},
  ) {
    const req = http.expectOne(PASSWORD_URL);
    if (status === 204) req.flush(null, { status: 204, statusText: 'No Content' });
    else req.flush(body, { status, statusText: 'x', headers: new HttpHeaders(headers) });
    await settle();
  }

  it('renders the label and hint, no errors, and focuses Current password', async () => {
    await create();
    expect(submitButton().textContent?.trim()).toBe('Change password');
    expect(submitButton().classList).not.toContain('full');
    expect(el.textContent).toContain('Your other sessions will be signed out.');
    expect(errorText('current')).toBeNull();
    expect(document.activeElement).toBe(input('current'));
  });

  it('fullWidthSubmit stretches the button', async () => {
    await create(true);
    expect(submitButton().classList).toContain('full');
  });

  it('an empty submit shows every required error, sends nothing and focuses Current password', async () => {
    await create();
    await submit();
    expect(errorText('current')).toBe(M.currentRequired);
    expect(errorText('next')).toBe(M.passwordRequired);
    expect(errorText('confirm')).toBe(M.confirmRequired);
    http.expectNone(PASSWORD_URL);
    expect(submitted).toBe(0);
    expect(document.activeElement).toBe(input('current'));
  });

  it('checks length, same-as-current and mismatch on the client; errors clear once valid', async () => {
    await create();
    await fill('initial password', 'short', 'shorty');
    await submit();
    expect(errorText('next')).toBe(M.passwordTooShort);
    expect(errorText('confirm')).toBe(M.confirmMismatch);
    await type('next', 'initial password');
    expect(errorText('next')).toBe(M.sameAsCurrent);
    await type('next', 'my own password');
    await type('confirm', 'my own password');
    expect(errorText('next')).toBeNull();
    expect(errorText('confirm')).toBeNull();
    http.expectNone(PASSWORD_URL);
  });

  it('ok → sends the form, shows "Saving…", then emits submitted and changed', async () => {
    await create();
    await fill();
    await submit();
    expect(submitted).toBe(1);
    expect(submitButton().textContent).toContain('Saving…');
    expect(submitButton().getAttribute('aria-disabled')).toBe('true');
    expect(input('current').readOnly).toBe(true);
    const req = http.expectOne(PASSWORD_URL);
    expect(req.request.body).toEqual({
      currentPassword: 'initial password',
      newPassword: 'my own password',
      newPasswordConfirm: 'my own password',
    });
    expect(changed).toBe(0);
    req.flush(null, { status: 204, statusText: 'No Content' });
    await settle();
    expect(changed).toBe(1);
    expect(submitButton().textContent?.trim()).toBe('Change password');
  });

  it('a second click while saving sends nothing more', async () => {
    await create();
    await fill();
    await submit();
    await submit();
    await respond(204, null);
    expect(submitted).toBe(1);
    expect(changed).toBe(1);
  });

  it('reset() clears values, errors, banners and reveal toggles', async () => {
    await create();
    await fill();
    await submit();
    await respond(500, { error: 'internal' });
    el.querySelectorAll<HTMLButtonElement>('button.reveal')[0].click();
    await submit();
    await respond(400, { error: 'validation', fields: { currentPassword: M.currentWrong } });
    fixture.componentInstance.reset();
    await settle();
    expect(input('current').value).toBe('');
    expect(input('next').value).toBe('');
    expect(input('confirm').value).toBe('');
    expect(input('current').type).toBe('password');
    expect(errorText('current')).toBeNull();
    expect(banner()).toBeNull();
  });

  it('a wrong current password shows the field error, clears Current and focuses it', async () => {
    await create();
    await fill();
    await submit();
    await respond(400, { error: 'validation', fields: { currentPassword: M.currentWrong } });
    expect(errorText('current')).toBe(M.currentWrong);
    expect(input('current').value).toBe('');
    expect(input('next').value).toBe('my own password');
    expect(document.activeElement).toBe(input('current'));
    await type('current', 'x');
    expect(errorText('current')).toBeNull();
  });

  it('locked → banner with the minutes; unreachable and 5xx → their banners', async () => {
    await create();
    await fill();
    await submit();
    await respond(429, { error: 'locked', retryAfter: 840 }, { 'Retry-After': '840' });
    expect(banner()).toBe('Too many failed attempts. Try again in 14 minutes.');

    await fill();
    await submit();
    await respond(500, { error: 'internal' });
    expect(banner()).toContain('Something went wrong on the server.');

    await submit();
    http.expectOne(PASSWORD_URL).error(new ProgressEvent('error'));
    await settle();
    expect(banner()).toContain('Couldn’t reach the server.');
    expect(input('next').value).toBe('my own password');
  });

  it('every reveal toggle switches its field', async () => {
    await create();
    const toggles = el.querySelectorAll<HTMLButtonElement>('button.reveal');
    expect(toggles.length).toBe(3);
    toggles[1].click();
    await settle();
    expect(input('next').type).toBe('text');
    expect(toggles[1].getAttribute('aria-pressed')).toBe('true');
    expect(input('current').type).toBe('password');
  });
});
