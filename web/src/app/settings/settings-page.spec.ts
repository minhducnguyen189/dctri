import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';

import { AuthService } from '../core/auth/auth.service';
import { SettingsPage } from './settings-page';

describe('SettingsPage', () => {
  async function tabs(isAdmin: boolean) {
    await TestBed.configureTestingModule({
      imports: [SettingsPage],
      providers: [
        provideRouter([]),
        { provide: AuthService, useValue: { user: signal({ isAdmin }) } },
      ],
    }).compileComponents();
    const fixture = TestBed.createComponent(SettingsPage);
    await fixture.whenStable();
    const el = fixture.nativeElement as HTMLElement;
    return [...el.querySelectorAll('.tab')].map((t) => t.textContent?.trim());
  }

  it('shows every section to the admin', async () => {
    expect(await tabs(true)).toEqual(['Password', 'Backup', 'About']);
  });

  it('hides Backup from everyone else', async () => {
    expect(await tabs(false)).toEqual(['Password', 'About']);
  });
});
