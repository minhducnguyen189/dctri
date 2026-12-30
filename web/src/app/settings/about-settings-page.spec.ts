import { signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MatDialog } from '@angular/material/dialog';
import { Subject } from 'rxjs';

import { AuthService } from '../core/auth/auth.service';
import { updateInfo } from '../core/update/update.fixtures';
import { CheckProblem, UpdateInfo } from '../core/update/update.model';
import { UpdateService } from '../core/update/update.service';
import { UpdateDialog } from '../shell/update-dialog';
import { AboutSettingsPage } from './about-settings-page';

describe('AboutSettingsPage', () => {
  let fixture: ComponentFixture<AboutSettingsPage>;
  let el: HTMLElement;
  let info: ReturnType<typeof signal<UpdateInfo | null>>;
  let checks: Subject<CheckProblem | null>[];

  async function open(first: UpdateInfo | null, isAdmin = true) {
    info = signal(first);
    checks = [];
    await TestBed.configureTestingModule({
      imports: [AboutSettingsPage],
      providers: [
        { provide: AuthService, useValue: { user: signal({ isAdmin }) } },
        {
          provide: UpdateService,
          useValue: {
            info,
            check: () => {
              checks.push(new Subject());
              return checks.at(-1);
            },
          },
        },
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(AboutSettingsPage);
    el = fixture.nativeElement as HTMLElement;
    await settle();
  }

  async function settle() {
    fixture.detectChanges();
    await fixture.whenStable();
  }

  async function finish(problem: CheckProblem | null) {
    checks.at(-1)!.next(problem);
    checks.at(-1)!.complete();
    await settle();
  }

  const text = (sel: string) =>
    el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim() ?? null;
  const button = () => el.querySelector<HTMLButtonElement>('button.check');
  const minutesAgo = (n: number) => new Date(Date.now() - n * 60_000).toISOString();

  it('shows the version, its release notes and the last check', async () => {
    await open(updateInfo({ latest: null, checkedAt: minutesAgo(180) }));
    expect(text('.number')).toBe('1.1.0');
    expect(el.querySelector('a.notes')?.getAttribute('href')).toContain('/tag/v1.1.0');
    expect(text('.checked')).toBe('Last checked 3 h ago');
    expect(text('[role="status"]')).toBe('');
  });

  it('says when nothing has been checked yet', async () => {
    await open(updateInfo({ latest: null, checkedAt: null }));
    expect(text('.checked')).toBe('Not checked yet');
  });

  it('checks once at a time, then says dctri is up to date', async () => {
    await open(updateInfo({ latest: null, checkedAt: minutesAgo(180) }));
    button()!.click();
    await settle();
    expect(text('button.check')).toBe('Checking…');
    expect(button()!.getAttribute('aria-disabled')).toBe('true');
    button()!.click();
    expect(checks.length).toBe(1);

    info.set(updateInfo({ latest: null, checkedAt: minutesAgo(0) }));
    await finish(null);
    expect(text('button.check')).toBe('Check for updates');
    expect(text('[role="status"]')).toBe('dctri is up to date.');
    expect(text('.checked')).toBe('Last checked just now');
  });

  it('offers a newer version through the update dialog', async () => {
    await open(updateInfo());
    expect(text('[role="status"]')).toBe('dctri 1.2.0 is available.');
    const dialog = vi.spyOn(TestBed.inject(MatDialog), 'open').mockReturnValue(null as never);
    el.querySelector<HTMLButtonElement>('button.view')!.click();
    await vi.waitFor(() => expect(dialog).toHaveBeenCalledWith(UpdateDialog, expect.anything()));
  });

  it.each([
    ['registry', 'Couldn’t check for updates. dctri got no usable answer from ghcr.io.'],
    ['unreachable', 'Couldn’t check for updates. The dctri server didn’t respond.'],
    ['server', 'Couldn’t check for updates. Something went wrong on the server.'],
  ] as const)('a failed check (%s) says why and can be repeated', async (problem, message) => {
    await open(updateInfo({ latest: null }));
    button()!.click();
    await finish(problem);
    expect(text('[role="status"]')).toContain(message);
    expect(text('[role="status"]')).not.toContain('up to date');
    button()!.click();
    await finish(null);
    expect(text('[role="status"]')).toBe('dctri is up to date.');
  });

  it('other users see the version but can’t check', async () => {
    await open(updateInfo({ latest: null }), false);
    expect(text('.number')).toBe('1.1.0');
    expect(button()).toBeNull();
  });

  it('a build that isn’t a release can’t be checked', async () => {
    await open(
      updateInfo({ current: 'dev', currentReleaseUrl: '', latest: null, checkedAt: null }),
    );
    expect(text('.number')).toBe('dev');
    expect(text('app-banner')).toBe(
      'This build isn’t a release, so dctri can’t check it for updates.',
    );
    expect(button()).toBeNull();
    expect(el.querySelector('a.notes, .checked')).toBeNull();
  });

  it('waits for the version', async () => {
    await open(null);
    expect(text('.loading')).toBe('Loading version…');
    expect(button()).toBeNull();
  });
});
