import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { Subject } from 'rxjs';

import { ApplyResult, RestoreSource, UploadEvent } from '../../core/backup/restore.model';
import { RestoreService } from '../../core/backup/restore.service';
import { RestoreDialog } from './restore-dialog';

const NAME = 'dctri-backup-20261208-101500.tar.gz';
const CREATED = new Date(2026, 11, 8, 10, 15).toISOString(); // shown in the local time zone
const READY: UploadEvent = { kind: 'ready', id: 'x', appVersion: '1.0.0', createdAt: CREATED };

describe('RestoreDialog', () => {
  let fixture: ComponentFixture<RestoreDialog>;
  let el: HTMLElement;
  let ref: { close: ReturnType<typeof vi.fn>; disableClose: boolean };
  let service: { upload: ReturnType<typeof vi.fn>; apply: ReturnType<typeof vi.fn> };
  let uploads: Subject<UploadEvent>;
  let applied: Subject<ApplyResult>;

  async function create(source: RestoreSource = 'settings') {
    ref = { close: vi.fn(), disableClose: false };
    service = {
      upload: vi.fn(() => (uploads = new Subject<UploadEvent>())),
      apply: vi.fn(() => (applied = new Subject<ApplyResult>())),
    };
    await TestBed.configureTestingModule({
      imports: [RestoreDialog],
      providers: [
        { provide: RestoreService, useValue: service },
        { provide: MatDialogRef, useValue: ref },
        { provide: MAT_DIALOG_DATA, useValue: { source } },
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(RestoreDialog);
    el = fixture.nativeElement as HTMLElement;
    document.body.appendChild(el); // so focus() works
    await settle();
  }

  afterEach(() => el.remove());

  async function settle() {
    fixture.detectChanges();
    await fixture.whenStable();
  }

  const text = (n: Element | null) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? null;
  const banner = () => el.querySelector('app-banner');
  const status = () => text(el.querySelector('p.sr-only[role="status"]'));
  const picker = () => el.querySelector<HTMLInputElement>('input[type="file"]')!;
  const field = () => el.querySelector<HTMLInputElement>('input.field-control')!;
  const button = (cls: string) => el.querySelector<HTMLButtonElement>(`button.${cls}`)!;
  const buttons = () => [...el.querySelectorAll('.actions button')].map(text);

  async function choose(name = NAME) {
    Object.defineProperty(picker(), 'files', {
      configurable: true,
      value: [new File(['x'], name)],
    });
    picker().dispatchEvent(new Event('change'));
    await settle();
  }
  async function uploaded(e: UploadEvent) {
    uploads.next(e);
    await settle();
  }
  async function type(value: string) {
    field().value = value;
    field().dispatchEvent(new Event('input'));
    await settle();
  }
  async function submit() {
    el.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }));
    await settle();
  }
  async function restoring() {
    await choose();
    await uploaded(READY);
    await type('RESTORE');
    await submit();
  }
  async function answer(r: ApplyResult) {
    applied.next(r);
    await settle();
  }

  it('choose: explains the check and opens the file picker', async () => {
    await create();
    expect(text(el.querySelector('h2'))).toBe('Restore backup');
    expect(text(el.querySelector('p'))).toBe(
      'Choose a dctri-backup-….tar.gz file. dctri checks it first; nothing changes until you confirm.',
    );
    expect(buttons()).toEqual(['Cancel', 'Choose file']);
    const open = vi.spyOn(picker(), 'click').mockImplementation(() => undefined);
    button('next').click();
    expect(open).toHaveBeenCalledOnce();
    button('cancel').click();
    expect(ref.close).toHaveBeenCalledExactlyOnceWith();
  });

  it('uploading: shows the progress and keeps the focus on Cancel', async () => {
    await create();
    await choose();
    await uploaded({ kind: 'progress', percent: 62 });
    expect(text(el.querySelector('p'))).toBe(`File: ${NAME}`);
    expect(text(el.querySelector('.progress'))).toBe('Uploading…62%');
    expect(el.querySelector('[role="progressbar"]')?.getAttribute('aria-valuenow')).toBe('62');
    expect(status()).toBe('Uploading…');
    expect(buttons()).toEqual(['Cancel']);
    expect(document.activeElement).toBe(button('cancel'));
  });

  it('checking: follows once everything is sent', async () => {
    await create();
    await choose();
    await uploaded({ kind: 'progress', percent: 100 });
    expect(document.activeElement).toBe(button('cancel'));
    expect(text(el.querySelector('.working'))).toBe('Checking the backup…');
    expect(status()).toBe('Checking the backup…');
    expect(el.querySelector('[role="progressbar"]')).toBeNull();
  });

  it('closing the dialog cancels the upload', async () => {
    await create();
    await choose();
    expect(uploads.observed).toBe(true);
    fixture.destroy();
    expect(uploads.observed).toBe(false);
  });

  it('confirm: says what is replaced and needs RESTORE, exactly', async () => {
    await create();
    await choose();
    await uploaded(READY);
    expect(text(el.querySelectorAll('p')[1])).toBe('dctri 1.0.0 · created 2026-12-08 10:15');
    expect(text(banner())).toBe(
      'All current users, scans, schedules and settings will be replaced. Everyone will be signed out, and running scans are cancelled. To keep the current data, download a backup first.',
    );
    expect(text(el.querySelector('label'))).toBe('Type RESTORE to confirm');
    expect(document.activeElement).toBe(field());
    for (const wrong of ['', 'restore', 'RESTORE ', 'RESTOR']) {
      await type(wrong);
      expect(button('confirm').getAttribute('aria-disabled'), wrong).toBe('true');
      await submit();
    }
    expect(service.apply).not.toHaveBeenCalled();
    await type('RESTORE');
    expect(button('confirm').getAttribute('aria-disabled')).not.toBe('true');
    await submit();
    expect(service.apply).toHaveBeenCalledExactlyOnceWith('settings', 'x');
  });

  it('confirm on a fresh install: nothing is lost, so no warning', async () => {
    await create('setup');
    await choose();
    await uploaded(READY);
    expect(banner()?.classList).toContain('info');
    expect(text(banner())).toBe(
      'dctri will use the users, scans, schedules and settings in this backup. You’ll sign in with an account from it.',
    );
    await type('RESTORE');
    await submit();
    expect(service.apply).toHaveBeenCalledExactlyOnceWith('setup', 'x');
  });

  it('confirm: leaves out a time it doesn’t know', async () => {
    await create();
    await choose();
    await uploaded({ kind: 'ready', id: 'x', appVersion: '1.0.0', createdAt: '' });
    expect(text(el.querySelectorAll('p')[1])).toBe('dctri 1.0.0');
  });

  it('restoring: can’t be closed or sent twice', async () => {
    await create();
    await restoring();
    expect(ref.disableClose).toBe(true);
    expect(text(button('confirm'))).toBe('Restoring…');
    expect(text(el.querySelector('form .muted'))).toBe(
      'This can take a minute. Keep this page open.',
    );
    expect(status()).toBe('Restoring… This can take a minute. Keep this page open.');
    expect(field().readOnly).toBe(true);
    button('cancel').click();
    await submit();
    expect(ref.close).not.toHaveBeenCalled();
    expect(service.apply).toHaveBeenCalledOnce();
    await answer({ kind: 'restored' });
    expect(ref.close).toHaveBeenCalledExactlyOnceWith('restored');
  });

  it.each<[UploadEvent, string]>([
    [
      { kind: 'rejected', reason: 'newer', appVersion: '1.3.0', currentVersion: '1.1.0' },
      'This backup was made by dctri 1.3.0, newer than this install (1.1.0). Upgrade dctri first. Nothing was changed.',
    ],
    [
      { kind: 'rejected', reason: 'not-a-backup' },
      'This isn’t a dctri backup. Choose a dctri-backup-….tar.gz file downloaded from Settings → Backup. Nothing was changed.',
    ],
    [
      { kind: 'rejected', reason: 'corrupted' },
      'This backup is damaged. Its contents are incomplete or can’t be read. Try another copy of the file. Nothing was changed.',
    ],
    [
      { kind: 'failed', reason: 'disk-full' },
      'Not enough disk space to restore. dctri needs free space in its data volume, about twice the size of the backup’s database. Free some space, then try again. Nothing was changed.',
    ],
    [
      { kind: 'failed', reason: 'unreachable' },
      'Couldn’t upload the backup. The server didn’t respond or the connection dropped. Check that the dctri container is running with docker compose ps, then try again. Nothing was changed.',
    ],
    [
      { kind: 'failed', reason: 'server' },
      'Couldn’t check the backup. Something went wrong on the server. Check the logs with docker compose logs dctri, then try again. Nothing was changed.',
    ],
  ])('AC 3: upload answered with %o', async (event, message) => {
    await create();
    await choose();
    await uploaded(event);
    expect(banner()?.getAttribute('role')).toBe('alert');
    expect(text(banner())).toBe(message);
    expect(buttons()).toEqual(['Close', 'Choose another file']);
    expect(document.activeElement).toBe(button('next'));
    await choose('other.tar.gz');
    expect(service.upload).toHaveBeenCalledTimes(2);
    expect(text(el.querySelector('p'))).toBe('File: other.tar.gz');
  });

  it.each<[ApplyResult, string, string]>([
    [
      { kind: 'failed', reason: 'upgrade-running' },
      'A container upgrade is running. Wait until it finishes, then try again. Nothing was changed.',
      'Try again',
    ],
    [
      { kind: 'failed', reason: 'busy' },
      'Another restore is running. Wait a minute, then try again.',
      'Try again',
    ],
    [
      { kind: 'failed', reason: 'expired' },
      'This upload has expired. Uploaded backups are kept for 30 minutes, and a newer upload replaces them. Choose the file again. Nothing was changed.',
      'Choose another file',
    ],
    [
      { kind: 'failed', reason: 'not-restored' },
      'Couldn’t restore the backup. Your data is unchanged. Scans that were running have stopped. Check the logs with docker compose logs dctri, then try again.',
      'Choose another file',
    ],
  ])('AC 4: restore answered with %o', async (result, message, next) => {
    await create();
    await restoring();
    await answer(result);
    expect(text(banner())).toBe(message);
    expect(buttons()).toEqual(['Close', next]);
    expect(ref.disableClose).toBe(false);
    expect(document.activeElement).toBe(button('next'));
    if (next === 'Try again') {
      button('next').click();
      await settle();
      expect(service.apply).toHaveBeenCalledTimes(2);
      expect(text(button('confirm'))).toBe('Restoring…');
    }
  });

  it('a busy upload is sent again with the same file', async () => {
    await create();
    await choose();
    await uploaded({ kind: 'failed', reason: 'busy' });
    expect(buttons()).toEqual(['Close', 'Try again']);
    button('next').click();
    await settle();
    expect(service.upload.mock.calls[1][1]).toBe(service.upload.mock.calls[0][1]);
  });

  it('lost: the outcome is unknown, so it only offers to reload', async () => {
    await create();
    await restoring();
    await answer({ kind: 'lost' });
    expect(text(banner())).toBe(
      'Lost contact with dctri during the restore. It may still have finished. Reload the page: if it worked, you’ll be asked to sign in.',
    );
    expect(buttons()).toEqual(['Reload page']);
  });

  it('closes when someone else created the admin meanwhile', async () => {
    await create('setup');
    await choose();
    await uploaded({ kind: 'already-set-up' });
    expect(ref.close).toHaveBeenCalledExactlyOnceWith('already-set-up');
  });
});
