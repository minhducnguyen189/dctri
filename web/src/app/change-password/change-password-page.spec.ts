import { HttpHeaders, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';

import { PASSWORD_URL } from '../core/account/account.service';
import { AuthService, LOGOUT_URL } from '../core/auth/auth.service';
import { ChangePasswordPage } from './change-password-page';

describe('ChangePasswordPage', () => {
  let fixture: ComponentFixture<ChangePasswordPage>;
  let http: HttpTestingController;
  let el: HTMLElement;
  let navigate: ReturnType<typeof vi.spyOn>;
  let auth: AuthService;

  async function create(query: Record<string, string> = {}) {
    await TestBed.configureTestingModule({
      imports: [ChangePasswordPage],
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        {
          provide: ActivatedRoute,
          useValue: { snapshot: { queryParamMap: convertToParamMap(query) } },
        },
      ],
    }).compileComponents();
    auth = TestBed.inject(AuthService);
    auth.user.set({ id: '0190a000-0000-7000-8000-000000000003', username: 'bob', isAdmin: false, mustChangePassword: true });
    navigate = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
    fixture = TestBed.createComponent(ChangePasswordPage);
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

  it('shows the signed-in username, no errors, and focuses Current password', async () => {
    await create();
    expect(el.querySelector('h1')?.textContent).toContain('Choose a new password');
    expect(el.textContent).toContain('Signed in as bob');
    expect(submitButton().textContent?.trim()).toBe('Change password and continue');
    expect(submitButton().classList).toContain('full');
    expect(errorText('current')).toBeNull();
    expect(document.activeElement).toBe(input('current'));
  });

  it('ok → sends the form, shows "Saving…", clears the flag and goes to the safe returnUrl', async () => {
    await create({ returnUrl: '/users' });
    await fill();
    await submit();
    expect(submitButton().textContent).toContain('Saving…');
    expect(submitButton().getAttribute('aria-disabled')).toBe('true');
    const req = http.expectOne(PASSWORD_URL);
    expect(req.request.body).toEqual({
      currentPassword: 'initial password',
      newPassword: 'my own password',
      newPasswordConfirm: 'my own password',
    });
    req.flush(null, { status: 204, statusText: 'No Content' });
    await settle();
    expect(auth.user()?.mustChangePassword).toBe(false);
    expect(navigate).toHaveBeenCalledWith('/users', { replaceUrl: true });
  });

  it('ok → navigates to /images by default and lifts the restriction', async () => {
    await create({ returnUrl: '//evil.example' });
    await fill();
    await submit();
    await respond(204, null);
    expect(auth.user()?.mustChangePassword).toBe(false);
    expect(navigate).toHaveBeenCalledWith('/images', { replaceUrl: true });
  });

  it('Log out signs out and goes to /login?reason=signed-out', async () => {
    await create();
    el.querySelector<HTMLButtonElement>('.foot .link')!.click();
    await settle();
    http.expectOne(LOGOUT_URL).flush(null, { status: 204, statusText: 'No Content' });
    await settle();
    expect(navigate).toHaveBeenCalledWith('/login?reason=signed-out', { replaceUrl: true });
  });

  it('a failed log out shows its banner', async () => {
    await create();
    el.querySelector<HTMLButtonElement>('.foot .link')!.click();
    await settle();
    http.expectOne(LOGOUT_URL).flush({ error: 'internal' }, { status: 500, statusText: 'x' });
    await settle();
    expect(banner()).toContain('Something went wrong on the server.');
    expect(navigate).not.toHaveBeenCalled();
  });
});
