import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';

import { PASSWORD_URL } from '../core/account/account.service';
import { ACCOUNT_MESSAGES as M } from '../shared/form-field/account-messages';
import { PasswordSettingsPage } from './password-settings-page';

describe('PasswordSettingsPage', () => {
  let fixture: ComponentFixture<PasswordSettingsPage>;
  let http: HttpTestingController;
  let el: HTMLElement;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [PasswordSettingsPage],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    }).compileComponents();
    fixture = TestBed.createComponent(PasswordSettingsPage);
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

  const input = (f: string) => el.querySelector<HTMLInputElement>(`#cp-${f}`)!;
  const errorText = (f: string) => el.querySelector(`#cp-${f}-error`)?.textContent?.trim() ?? null;
  const okBanner = () => el.querySelector<HTMLElement>('app-banner.ok');

  async function type(f: string, value: string) {
    input(f).value = value;
    input(f).dispatchEvent(new Event('input'));
    await settle();
  }

  async function fillAndSubmit(cur = 'my current password', next = 'a brand new password') {
    await type('current', cur);
    await type('next', next);
    await type('confirm', next);
    el.querySelector<HTMLButtonElement>('button[type="submit"]')!.click();
    await settle();
  }

  it('shows the form with "Change password", no banner, and focuses Current password', () => {
    expect(el.querySelector('button[type="submit"]')?.textContent?.trim()).toBe('Change password');
    expect(okBanner()).toBeNull();
    expect(document.activeElement).toBe(input('current'));
  });

  it('AC 1: success shows the banner, clears every field and focuses the banner', async () => {
    await fillAndSubmit();
    http.expectOne(PASSWORD_URL).flush(null, { status: 204, statusText: 'No Content' });
    await settle();
    const banner = okBanner()!;
    expect(banner.textContent?.replace(/\s+/g, ' ').trim()).toBe(
      'Password changed. Your other sessions were signed out.',
    );
    expect(banner.getAttribute('role')).toBe('status');
    expect(input('current').value).toBe('');
    expect(input('next').value).toBe('');
    expect(input('confirm').value).toBe('');
    expect(errorText('current')).toBeNull();
    expect(document.activeElement).toBe(banner);
  });

  it('the next submit hides the success banner', async () => {
    await fillAndSubmit();
    http.expectOne(PASSWORD_URL).flush(null, { status: 204, statusText: 'No Content' });
    await settle();
    await fillAndSubmit('a brand new password', 'another new password');
    expect(okBanner()).toBeNull();
    http.expectOne(PASSWORD_URL).flush(null, { status: 204, statusText: 'No Content' });
    await settle();
  });

  it('AC 2: a wrong current password shows the error and no success banner', async () => {
    await fillAndSubmit();
    http
      .expectOne(PASSWORD_URL)
      .flush(
        { error: 'validation', fields: { currentPassword: M.currentWrong } },
        { status: 400, statusText: 'x' },
      );
    await settle();
    expect(errorText('current')).toBe(M.currentWrong);
    expect(okBanner()).toBeNull();
  });

  it('AC 3: a new password under 12 characters shows the error and sends nothing', async () => {
    await fillAndSubmit('my current password', 'short');
    expect(errorText('next')).toBe(M.passwordTooShort);
    http.expectNone(PASSWORD_URL);
  });
});
