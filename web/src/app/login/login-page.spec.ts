import { HttpHeaders, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';

import { LOGIN_URL } from '../core/auth/auth.service';
import { LOGIN_MESSAGES, LoginPage } from './login-page';

describe('LoginPage', () => {
  let fixture: ComponentFixture<LoginPage>;
  let http: HttpTestingController;
  let el: HTMLElement;
  let navigate: ReturnType<typeof vi.spyOn>;

  async function create(query: Record<string, string> = {}) {
    await TestBed.configureTestingModule({
      imports: [LoginPage],
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ActivatedRoute, useValue: { snapshot: { queryParamMap: convertToParamMap(query) } } },
      ],
    }).compileComponents();
    navigate = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
    fixture = TestBed.createComponent(LoginPage);
    http = TestBed.inject(HttpTestingController);
    el = fixture.nativeElement as HTMLElement;
    document.body.appendChild(el); // so focus() works
    await settle();
  }

  afterEach(() => {
    http.verify();
    el.remove();
  });

  async function settle() {
    fixture.detectChanges();
    await fixture.whenStable();
    await Promise.resolve(); // queued focus()
  }

  const input = (f: string) => el.querySelector<HTMLInputElement>(`#login-${f}`)!;
  const errorText = (f: string) => el.querySelector(`#login-${f}-error`)?.textContent?.trim() ?? null;
  const submitButton = () => el.querySelector<HTMLButtonElement>('button[type="submit"]')!;
  const banners = () =>
    [...el.querySelectorAll('app-banner')].map((b) => ({
      text: b.textContent?.replace(/\s+/g, ' ').trim(),
      role: b.getAttribute('role'),
      tone: ['err', 'info', 'ok'].find((t) => b.classList.contains(t)) ?? 'warn',
    }));

  async function type(f: string, value: string) {
    input(f).value = value;
    input(f).dispatchEvent(new Event('input'));
    await settle();
  }

  async function submit() {
    submitButton().click();
    await settle();
  }

  async function signIn(user = 'alice', pass = 'secret password') {
    await type('username', user);
    await type('password', pass);
    await submit();
  }

  async function respond(status: number, body: object | string, headers: Record<string, string> = {}) {
    const req = http.expectOne(LOGIN_URL);
    if (status === 200) req.flush(body);
    else req.flush(body, { status, statusText: 'x', headers: new HttpHeaders(headers) });
    await settle();
  }

  it('starts with no errors or banners and focuses Username', async () => {
    await create();
    expect(errorText('username')).toBeNull();
    expect(errorText('password')).toBeNull();
    expect(banners()).toEqual([]);
    expect(document.activeElement).toBe(input('username'));
    expect(input('password').getAttribute('autocomplete')).toBe('current-password');
  });

  it('an empty submit shows both required errors, sends nothing and focuses Username', async () => {
    await create();
    await submit();
    expect(errorText('username')).toBe(LOGIN_MESSAGES.usernameRequired);
    expect(errorText('password')).toBe(LOGIN_MESSAGES.passwordRequired);
    expect(document.activeElement).toBe(input('username'));
    http.expectNone(LOGIN_URL);
    await type('username', 'alice');
    expect(errorText('username')).toBeNull();
  });

  it('submitting shows "Signing in…", is read-only and ignores a second click', async () => {
    await create();
    await signIn();
    expect(submitButton().textContent?.trim()).toBe('Signing in…');
    expect(submitButton().getAttribute('aria-disabled')).toBe('true');
    expect(input('username').readOnly).toBe(true);
    await submit();
    const req = http.expectOne(LOGIN_URL);
    expect(req.request.body).toEqual({ username: 'alice', password: 'secret password' });
    req.flush({ user: { id: '0190a000-0000-7000-8000-000000000002', username: 'alice', isAdmin: false, mustChangePassword: false } });
    await settle();
  });

  it('sends the username trimmed and the password as typed', async () => {
    await create();
    await signIn('  alice ', ' pass ');
    expect(http.expectOne(LOGIN_URL).request.body).toEqual({ username: 'alice', password: ' pass ' });
  });

  it('ok → navigates to /images by default (AC 1)', async () => {
    await create();
    await signIn();
    await respond(200, { user: { id: '0190a000-0000-7000-8000-000000000002', username: 'alice', isAdmin: false, mustChangePassword: false } });
    expect(navigate).toHaveBeenCalledWith('/images', { replaceUrl: true });
  });

  it('ok with mustChangePassword → /change-password, keeping the safe returnUrl (story 004)', async () => {
    await create({ returnUrl: '/images?q=nginx' });
    const nav = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
    await signIn('bob', 'initial password');
    await respond(200, { user: { id: '0190a000-0000-7000-8000-000000000003', username: 'bob', isAdmin: false, mustChangePassword: true } });
    expect(nav).toHaveBeenCalledWith(['/change-password'], {
      queryParams: { returnUrl: '/images?q=nginx' },
      replaceUrl: true,
    });
    expect(navigate).not.toHaveBeenCalled();
  });

  it('ok → navigates to a safe returnUrl, ignores an unsafe one', async () => {
    await create({ returnUrl: '/images?q=nginx' });
    await signIn();
    await respond(200, { user: { id: '0190a000-0000-7000-8000-000000000002', username: 'alice', isAdmin: false, mustChangePassword: false } });
    expect(navigate).toHaveBeenCalledWith('/images?q=nginx', { replaceUrl: true });

    TestBed.resetTestingModule();
    el.remove();
    await create({ returnUrl: '//evil.example' });
    await signIn();
    await respond(200, { user: { id: '0190a000-0000-7000-8000-000000000002', username: 'alice', isAdmin: false, mustChangePassword: false } });
    expect(navigate).toHaveBeenCalledWith('/images', { replaceUrl: true });
  });

  it('invalid → banner, password cleared and focused, no field errors (AC 2)', async () => {
    await create();
    await signIn();
    await respond(401, { error: 'invalid_credentials' });
    expect(banners()).toEqual([{ text: 'Invalid username or password', role: 'alert', tone: 'err' }]);
    expect(input('username').value).toBe('alice');
    expect(input('password').value).toBe('');
    expect(document.activeElement).toBe(input('password'));
    expect(errorText('password')).toBeNull();
    expect(submitButton().textContent?.trim()).toBe('Sign in');
  });

  it('locked → minutes from Retry-After, singular under a minute, button enabled (AC 5)', async () => {
    await create();
    await signIn();
    await respond(429, { error: 'locked', retryAfter: 612 }, { 'Retry-After': '612' });
    expect(banners()).toEqual([
      { text: 'Too many failed attempts. Try again in 11 minutes.', role: 'alert', tone: 'err' },
    ]);
    expect(input('password').value).toBe('');
    expect(submitButton().getAttribute('aria-disabled')).toBeNull();

    await type('password', 'again');
    await submit();
    await respond(429, { error: 'locked', retryAfter: 30 }, { 'Retry-After': '30' });
    expect(banners()[0].text).toBe('Too many failed attempts. Try again in 1 minute.');
  });

  it('server field errors show inline', async () => {
    await create();
    await signIn();
    await respond(400, { error: 'validation', fields: { username: 'Enter a username' } });
    expect(errorText('username')).toBe('Enter a username');
    expect(document.activeElement).toBe(input('username'));
  });

  it('unreachable and 5xx show their banners and keep the input', async () => {
    await create();
    await signIn();
    http.expectOne(LOGIN_URL).error(new ProgressEvent('error'));
    await settle();
    expect(banners()[0].text).toContain('Couldn’t reach the server.');
    expect(input('password').value).toBe('secret password');

    await submit();
    await respond(500, { error: 'internal' });
    expect(banners()[0].text).toContain('Something went wrong on the server.');
  });

  it.each([
    ['signed-out', 'You’ve been signed out.'],
    ['expired', 'Your session has expired. Sign in again.'],
  ])('?reason=%s shows an info banner that the first submit clears', async (reason, text) => {
    await create({ reason });
    expect(banners()).toEqual([{ text, role: 'status', tone: 'info' }]);
    await submit();
    expect(banners()).toEqual([]);
  });

  it('?reason=restored says which accounts work now', async () => {
    await create({ reason: 'restored' });
    expect(banners()).toEqual([
      { text: 'Backup restored. Sign in with an account from the backup.', role: 'status', tone: 'ok' },
    ]);
  });

  it('ignores an unknown reason', async () => {
    await create({ reason: '<script>' });
    expect(banners()).toEqual([]);
  });

  it('the reveal toggle switches the type and aria-pressed', async () => {
    await create();
    const toggle = el.querySelector<HTMLButtonElement>('button.reveal')!;
    expect(input('password').type).toBe('password');
    toggle.click();
    await settle();
    expect(input('password').type).toBe('text');
    expect(toggle.getAttribute('aria-pressed')).toBe('true');
    expect(toggle.textContent?.trim()).toBe('Hide');
  });

  it('links to the status page', async () => {
    await create();
    expect(el.querySelector('.foot a')?.getAttribute('href')).toBe('/status');
  });
});
