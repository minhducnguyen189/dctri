import { provideHttpClient } from '@angular/common/http';
import {
  HttpTestingController,
  TestRequest,
  provideHttpClientTesting,
} from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';

import { BACKUP_URL } from '../core/backup/backup.service';
import { RestoreLauncher } from '../shared/restore-dialog/restore-launcher';
import { BackupSettingsPage } from './backup-settings-page';

const NAME = 'dctri-backup-20261225-143005.tar.gz';

describe('BackupSettingsPage', () => {
  let fixture: ComponentFixture<BackupSettingsPage>;
  let http: HttpTestingController;
  let el: HTMLElement;
  let saved: { name: string; href: string }[];
  const { createObjectURL, revokeObjectURL } = URL;

  beforeEach(async () => {
    saved = [];
    // jsdom has neither object URLs nor downloads.
    URL.createObjectURL = () => 'blob:backup';
    URL.revokeObjectURL = () => undefined;
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      saved.push({ name: this.download, href: this.href });
    });
    await TestBed.configureTestingModule({
      imports: [BackupSettingsPage],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    }).compileComponents();
    fixture = TestBed.createComponent(BackupSettingsPage);
    http = TestBed.inject(HttpTestingController);
    el = fixture.nativeElement as HTMLElement;
    await settle();
  });

  afterEach(() => {
    http.verify();
    vi.restoreAllMocks();
    Object.assign(URL, { createObjectURL, revokeObjectURL });
  });

  async function settle() {
    fixture.detectChanges();
    await fixture.whenStable();
  }

  const text = (n: Element | null) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? null;
  const button = () => el.querySelector<HTMLButtonElement>('button')!;
  const result = () => el.querySelector<HTMLElement>('app-banner.result');
  const announced = () => text(el.querySelector('p.sr-only[role="status"]'));

  async function click(): Promise<TestRequest> {
    button().click();
    await settle();
    return http.expectOne(BACKUP_URL);
  }

  async function succeed(req: TestRequest, size = 4_200_000) {
    req.flush(new Blob([new Uint8Array(size)]), {
      headers: {
        'Content-Type': 'application/gzip',
        'Content-Disposition': `attachment; filename="${NAME}"`,
      },
    });
    await settle();
  }

  async function fail(req: TestRequest, status: number) {
    req.flush(new Blob(['{}']), { status, statusText: 'x' });
    await settle();
  }

  it('ready: says what the file holds and warns about password hashes', () => {
    expect(text(el.querySelector('h2'))).toBe('Download backup');
    expect(text(el.querySelector('.card p'))).toBe(
      'Users, scan history, schedules and settings in one file. Container images, volumes and the Trivy cache are not included.',
    );
    expect(text(el.querySelector('.card app-banner'))).toBe(
      'The file contains password hashes. Store it somewhere safe.',
    );
    expect(text(button())).toBe('Download backup');
    expect(result()).toBeNull();
    expect(announced()).toBe('');
  });

  it('preparing: the button stays focusable, and a second click sends nothing', async () => {
    const req = await click();
    expect(text(button())).toBe('Preparing backup…');
    expect(button().getAttribute('aria-disabled')).toBe('true');
    expect(button().disabled).toBe(false);
    expect(announced()).toBe('Preparing backup…');
    button().click();
    await settle();
    await succeed(req); // http.verify() fails if there was a second request
  });

  it('AC 1: saves the file under the server’s name and says so', async () => {
    await succeed(await click());
    expect(saved).toEqual([{ name: NAME, href: 'blob:backup' }]);
    expect(text(result())).toBe(`Backup ready. Your browser is saving ${NAME} (4.2 MB).`);
    expect(result()?.getAttribute('role')).toBe('status');
    expect(text(button())).toBe('Download backup');
    expect(button().hasAttribute('aria-disabled')).toBe(false);
    expect(announced()).toBe('');
  });

  it.each([
    [
      507,
      'Not enough disk space for the backup. dctri needs free space in its data volume, about the size of its database. Free some space, then try again.',
    ],
    [
      500,
      'Couldn’t create the backup. Something went wrong on the server. Check the logs with docker compose logs dctri, then try again.',
    ],
    [
      502,
      'Couldn’t download the backup. The server didn’t respond or the connection dropped. Check that the dctri container is running with docker compose ps, then try again.',
    ],
  ])('HTTP %i shows its error and saves nothing', async (status, message) => {
    await fail(await click(), status);
    expect(text(result())).toBe(message);
    expect(result()?.getAttribute('role')).toBe('alert');
    expect(text(button())).toBe('Download backup');
    expect(saved).toEqual([]);
  });

  it('a new click removes the last result', async () => {
    await fail(await click(), 500);
    const retry = await click();
    expect(result()).toBeNull();
    await succeed(retry);
    expect(result()?.classList).toContain('ok');
  });

  it('restore: explains itself and opens the dialog', () => {
    const open = vi.spyOn(TestBed.inject(RestoreLauncher), 'open').mockResolvedValue();
    const card = el.querySelector('[aria-labelledby="restore-heading"]')!;
    expect(text(card.querySelector('h2'))).toBe('Restore from backup');
    expect(text(card.querySelector('p'))).toBe(
      'Replace all of dctri’s data with a backup file, for example after moving to a new host. You can check the file before anything changes.',
    );
    const restore = card.querySelector('button')!;
    expect(text(restore)).toBe('Restore from backup…');
    restore.click();
    expect(open).toHaveBeenCalledExactlyOnceWith('settings');
  });

  it('leaving the page cancels the request', async () => {
    const req = await click();
    fixture.destroy();
    expect(req.cancelled).toBe(true);
    expect(saved).toEqual([]);
  });
});
