import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';

import { AuthService } from '../core/auth/auth.service';
import { SETUP_URL, SetupService } from '../core/setup/setup.service';
import { RestoreLauncher } from '../shared/restore-dialog/restore-launcher';
import { MESSAGES, SetupPage } from './setup-page';

describe('SetupPage', () => {
  let fixture: ComponentFixture<SetupPage>;
  let http: HttpTestingController;
  let el: HTMLElement;
  let navigate: ReturnType<typeof vi.spyOn>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [SetupPage],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    }).compileComponents();
    navigate = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
    fixture = TestBed.createComponent(SetupPage);
    http = TestBed.inject(HttpTestingController);
    el = fixture.nativeElement as HTMLElement;
    document.body.appendChild(el); // so focus() works
    await fixture.whenStable();
  });

  afterEach(() => {
    http.verify();
    el.remove();
  });

  const input = (f: string) => el.querySelector<HTMLInputElement>(`#setup-${f}`)!;
  const errorText = (f: string) => el.querySelector(`#setup-${f}-error`)?.textContent?.trim() ?? null;
  const submitButton = () => el.querySelector<HTMLButtonElement>('button[type="submit"]')!;
  const banner = () => el.querySelector('app-banner')?.textContent?.replace(/\s+/g, ' ').trim() ?? null;

  async function type(f: string, value: string, blur = true) {
    const i = input(f);
    i.value = value;
    i.dispatchEvent(new Event('input'));
    if (blur) i.dispatchEvent(new Event('blur'));
    await fixture.whenStable();
  }

  async function fillValid() {
    await type('username', 'admin');
    await type('password', 'twelve chars');
    await type('confirm', 'twelve chars');
  }

  async function submit() {
    submitButton().click();
    await fixture.whenStable();
  }

  async function respond(body: object | string, status = 201, statusText = 'Created') {
    http.expectOne(SETUP_URL).flush(body, { status, statusText });
    await fixture.whenStable();
  }

  it('renders the form with labels, hints and no errors on load', () => {
    expect(el.querySelector('h1')?.textContent).toContain('Create the admin account');
    expect(el.textContent).toContain('No users exist yet. This account manages other users.');
    expect(el.querySelector('label[for="setup-username"]')?.textContent).toBe('Username');
    expect(el.querySelector('label[for="setup-password"]')?.textContent).toBe('Password');
    expect(el.querySelector('label[for="setup-confirm"]')?.textContent).toBe('Confirm password');
    expect(el.textContent).toContain('At least 12 characters');
    expect(el.querySelectorAll('[role="alert"]').length).toBe(0);
    expect(submitButton().textContent?.trim()).toBe('Create admin and sign in');
    expect(input('username').autocomplete).toBe('username');
    expect(input('password').autocomplete).toBe('new-password');
    expect(input('confirm').autocomplete).toBe('new-password');
  });

  it('shows the short-password error on blur, not while typing', async () => {
    await type('password', 'short', false);
    expect(errorText('password')).toBeNull();
    input('password').dispatchEvent(new Event('blur'));
    await fixture.whenStable();
    expect(errorText('password')).toBe(MESSAGES.passwordTooShort);
    expect(input('password').getAttribute('aria-invalid')).toBe('true');
  });

  it('shows the mismatch error once Confirm password is touched', async () => {
    await type('password', 'twelve chars');
    await type('confirm', 'twelve charz');
    expect(errorText('confirm')).toBe(MESSAGES.confirmMismatch);
    await type('confirm', 'twelve chars');
    expect(errorText('confirm')).toBeNull();
  });

  it('on an invalid submit sends nothing, shows all errors and focuses the first invalid field (AC 3)', async () => {
    await type('username', 'admin');
    await type('password', 'elevenchars');
    await type('confirm', 'elevenchar');
    await submit();
    http.expectNone(SETUP_URL);
    expect(errorText('password')).toBe(MESSAGES.passwordTooShort);
    expect(errorText('confirm')).toBe(MESSAGES.confirmMismatch);
    expect(document.activeElement).toBe(input('password'));
    expect(submitButton().disabled).toBe(false);
  });

  it('an empty submit shows the required messages and focuses Username', async () => {
    await submit();
    http.expectNone(SETUP_URL);
    expect(errorText('username')).toBe(MESSAGES.usernameRequired);
    expect(errorText('password')).toBe(MESSAGES.passwordRequired);
    expect(errorText('confirm')).toBe(MESSAGES.confirmRequired);
    expect(document.activeElement).toBe(input('username'));
  });

  it('submits trimmed username, shows the busy state and ignores a second click', async () => {
    await type('username', '  admin  ');
    await type('password', ' twelve chars');
    await type('confirm', ' twelve chars');
    await submit();
    expect(submitButton().textContent?.trim()).toBe('Creating account…');
    expect(submitButton().getAttribute('aria-disabled')).toBe('true');
    expect(input('username').readOnly).toBe(true);
    await submit();
    const req = http.expectOne(SETUP_URL);
    expect(req.request.body).toEqual({ username: 'admin', password: ' twelve chars', passwordConfirm: ' twelve chars' });
    req.flush({ user: { id: '0190a000-0000-7000-8000-000000000001', username: 'admin', isAdmin: true, mustChangePassword: false } }, { status: 201, statusText: 'Created' });
    await fixture.whenStable();
  });

  it('navigates to / and marks setup done when created (AC 2)', async () => {
    const auth = TestBed.inject(AuthService);
    auth.user.set(null); // e.g. a guard checked the session before setup
    await fillValid();
    await submit();
    await respond({ user: { id: '0190a000-0000-7000-8000-000000000001', username: 'admin', isAdmin: true, mustChangePassword: false } });
    expect(navigate).toHaveBeenCalledWith('/', { replaceUrl: true });
    expect(TestBed.inject(SetupService).required()).toBe(false);
    expect(auth.user()).toBeUndefined(); // reloaded by the next guard, now with the new cookie
  });

  it('navigates to /login when setup was already done (409, AC 4)', async () => {
    await fillValid();
    await submit();
    await respond({ error: 'already_set_up' }, 409, 'Conflict');
    expect(navigate).toHaveBeenCalledWith('/login', { replaceUrl: true });
  });

  it('shows server field errors inline', async () => {
    await fillValid();
    await submit();
    await respond({ error: 'validation', fields: { username: MESSAGES.usernameInvalid } }, 400, 'Bad Request');
    expect(errorText('username')).toBe(MESSAGES.usernameInvalid);
    expect(document.activeElement).toBe(input('username'));
    expect(submitButton().textContent?.trim()).toBe('Create admin and sign in');
    await type('username', 'admin2');
    expect(errorText('username')).toBeNull();
  });

  it('shows the unreachable banner and keeps the input on a network error', async () => {
    await fillValid();
    await submit();
    http.expectOne(SETUP_URL).error(new ProgressEvent('error'));
    await fixture.whenStable();
    expect(banner()).toContain('Couldn’t reach the server.');
    expect(banner()).toContain('docker compose ps');
    expect(input('username').value).toBe('admin');
    expect(input('username').readOnly).toBe(false);
    expect(submitButton().textContent?.trim()).toBe('Create admin and sign in');
  });

  it('shows the server-error banner on 500 and clears it on the next submit', async () => {
    await fillValid();
    await submit();
    await respond({ error: 'internal' }, 500, 'Internal Server Error');
    expect(banner()).toContain('Something went wrong on the server.');
    expect(banner()).toContain('docker compose logs dctri');
    await submit();
    expect(banner()).toBeNull();
    await respond({ user: { id: '0190a000-0000-7000-8000-000000000001', username: 'admin', isAdmin: true, mustChangePassword: false } });
  });

  it('the reveal toggle switches the input type and aria-pressed', async () => {
    const toggle = el.querySelector<HTMLButtonElement>('button[aria-controls="setup-password"]')!;
    expect(input('password').type).toBe('password');
    expect(toggle.getAttribute('aria-pressed')).toBe('false');
    expect(toggle.textContent?.trim()).toBe('Show');
    toggle.click();
    await fixture.whenStable();
    expect(input('password').type).toBe('text');
    expect(toggle.getAttribute('aria-pressed')).toBe('true');
    expect(toggle.textContent?.trim()).toBe('Hide');
    expect(input('confirm').type).toBe('password');
  });

  it('AC 5: offers to restore a backup instead', () => {
    const open = vi.spyOn(TestBed.inject(RestoreLauncher), 'open').mockResolvedValue();
    const foot = el.querySelector('.foot')!;
    expect(foot.textContent?.replace(/\s+/g, ' ').trim()).toBe(
      'Moving from another host? Restore from backup',
    );
    foot.querySelector('button')!.click();
    expect(open).toHaveBeenCalledExactlyOnceWith('setup');
  });
});
