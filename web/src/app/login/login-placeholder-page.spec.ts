import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';

import { LoginPlaceholderPage } from './login-placeholder-page';

describe('LoginPlaceholderPage', () => {
  it('says the admin exists and links back to status', async () => {
    await TestBed.configureTestingModule({ imports: [LoginPlaceholderPage], providers: [provideRouter([])] }).compileComponents();
    const fixture = TestBed.createComponent(LoginPlaceholderPage);
    await fixture.whenStable();
    const el = fixture.nativeElement as HTMLElement;
    expect(el.querySelector('h1')?.textContent).toBe('Sign in');
    expect(el.textContent).toContain('The admin account is already set up.');
    expect(el.querySelector('app-banner')?.classList.contains('info')).toBe(true);
    expect(el.querySelector('a')?.getAttribute('href')).toBe('/');
  });
});
