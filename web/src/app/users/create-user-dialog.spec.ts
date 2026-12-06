import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MatDialogRef } from '@angular/material/dialog';

import { USERS_URL } from '../core/users/users.service';
import { ACCOUNT_MESSAGES as M } from '../shared/form-field/account-messages';
import { CreateUserDialog } from './create-user-dialog';

describe('CreateUserDialog', () => {
  let fixture: ComponentFixture<CreateUserDialog>;
  let http: HttpTestingController;
  let el: HTMLElement;
  let ref: { close: ReturnType<typeof vi.fn>; disableClose: boolean };
  const bob = {
    id: '0190a000-0000-7000-8000-000000000003',
    username: 'bob',
    isAdmin: false,
    mustChangePassword: true,
    createdAt: '2026-12-08T09:12:03.120Z',
  };

  beforeEach(async () => {
    ref = { close: vi.fn(), disableClose: false };
    await TestBed.configureTestingModule({
      imports: [CreateUserDialog],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: MatDialogRef, useValue: ref },
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(CreateUserDialog);
    http = TestBed.inject(HttpTestingController);
    el = fixture.nativeElement as HTMLElement;
    document.body.appendChild(el);
    await settle();
  });

  afterEach(() => {
    http.verify();
    el.remove();
  });

  async function settle() {
    fixture.detectChanges();
    await fixture.whenStable();
    await Promise.resolve();
  }

  const input = (f: string) => el.querySelector<HTMLInputElement>(`#cu-${f}`)!;
  const errorText = (f: string) => el.querySelector(`#cu-${f}-error`)?.textContent?.trim() ?? null;
  const submitButton = () => el.querySelector<HTMLButtonElement>('button[type="submit"]')!;
  const cancelButton = () => el.querySelector<HTMLButtonElement>('.actions button[type="button"]')!;
  const banner = () =>
    el.querySelector('app-banner')?.textContent?.replace(/\s+/g, ' ').trim() ?? null;

  async function type(f: string, value: string) {
    input(f).value = value;
    input(f).dispatchEvent(new Event('input'));
    await settle();
  }

  async function fill(user = 'bob', pass = 'initial password', confirm = pass) {
    await type('username', user);
    await type('password', pass);
    await type('confirm', confirm);
  }

  async function submit() {
    submitButton().click();
    await settle();
  }

  it('starts with the title, hints and no errors', () => {
    expect(el.querySelector('h2#create-user-title')?.textContent).toBe('Create user');
    expect(el.textContent).toContain(
      'At least 12 characters. Share it with them — they’ll change it at first sign-in.',
    );
    expect(errorText('username')).toBeNull();
    expect(errorText('password')).toBeNull();
  });

  it('an empty submit shows every error, sends nothing and focuses Username', async () => {
    await submit();
    expect(errorText('username')).toBe(M.usernameRequired);
    expect(errorText('password')).toBe(M.passwordRequired);
    expect(errorText('confirm')).toBe(M.confirmRequired);
    http.expectNone(USERS_URL);
    expect(document.activeElement).toBe(input('username'));
  });

  it('client rules match the server: pattern, length, mismatch; errors clear once valid', async () => {
    await fill('b', 'short', 'shorty');
    await submit();
    expect(errorText('username')).toBe(M.usernameInvalid);
    expect(errorText('password')).toBe(M.passwordTooShort);
    expect(errorText('confirm')).toBe(M.confirmMismatch);
    await fill();
    expect(errorText('username')).toBeNull();
    expect(errorText('password')).toBeNull();
    expect(errorText('confirm')).toBeNull();
    http.expectNone(USERS_URL);
  });

  it('submitting: busy "Creating…", close disabled, then closes with the created user (AC 2)', async () => {
    await fill('  bob ');
    await submit();
    expect(submitButton().textContent).toContain('Creating…');
    expect(submitButton().getAttribute('aria-disabled')).toBe('true');
    expect(ref.disableClose).toBe(true);
    cancelButton().click();
    expect(ref.close).not.toHaveBeenCalled();
    const req = http.expectOne(USERS_URL);
    expect(req.request.body).toEqual({
      username: 'bob',
      password: 'initial password',
      passwordConfirm: 'initial password',
    });
    req.flush({ user: bob }, { status: 201, statusText: 'Created' });
    await settle();
    expect(ref.close).toHaveBeenCalledWith(bob);
  });

  it('a 409 shows "Username already taken" on Username, keeps the passwords and focuses it (AC 3)', async () => {
    await fill('Alice');
    await submit();
    http
      .expectOne(USERS_URL)
      .flush(
        { error: 'username_taken', fields: { username: 'Username already taken' } },
        { status: 409, statusText: 'Conflict' },
      );
    await settle();
    expect(errorText('username')).toBe('Username already taken');
    expect(input('password').value).toBe('initial password');
    expect(document.activeElement).toBe(input('username'));
    expect(ref.close).not.toHaveBeenCalled();
    expect(ref.disableClose).toBe(false);
    await type('username', 'alice2');
    expect(errorText('username')).toBeNull();
  });

  it('server error and unreachable show banners and keep the input', async () => {
    await fill();
    await submit();
    http.expectOne(USERS_URL).flush({ error: 'internal' }, { status: 500, statusText: 'x' });
    await settle();
    expect(banner()).toContain('Something went wrong on the server.');
    await submit();
    http.expectOne(USERS_URL).error(new ProgressEvent('error'));
    await settle();
    expect(banner()).toContain('Couldn’t reach the server.');
    expect(input('username').value).toBe('bob');
  });

  it('Cancel closes without a result', () => {
    cancelButton().click();
    expect(ref.close).toHaveBeenCalledWith();
  });
});
