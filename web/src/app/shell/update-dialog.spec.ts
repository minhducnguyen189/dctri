import { signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MatDialogRef } from '@angular/material/dialog';
import { Subject } from 'rxjs';

import { AuthService } from '../core/auth/auth.service';
import { updateInfo, updateRun } from '../core/update/update.fixtures';
import { UpdateInfo, UpdateProblem } from '../core/update/update.model';
import { UpdateService } from '../core/update/update.service';
import { UpdateDialog } from './update-dialog';

describe('UpdateDialog', () => {
  let fixture: ComponentFixture<UpdateDialog>;
  let el: HTMLElement;
  let ref: { close: ReturnType<typeof vi.fn>; disableClose: boolean };
  let started: Subject<UpdateProblem | null>;
  const info = signal<UpdateInfo | null>(null);
  const silent = signal(false);
  const lost = signal(false);

  async function open(shown: UpdateInfo, isAdmin = true) {
    info.set(shown);
    silent.set(false);
    lost.set(false);
    started = new Subject();
    ref = { close: vi.fn(), disableClose: false };
    const updates = {
      info,
      silent,
      lost,
      running: () => info()?.update?.status === 'running',
      start: vi.fn(() => started),
    };
    await TestBed.configureTestingModule({
      imports: [UpdateDialog],
      providers: [
        { provide: MatDialogRef, useValue: ref },
        { provide: UpdateService, useValue: updates },
        { provide: AuthService, useValue: { user: signal({ isAdmin }) } },
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(UpdateDialog);
    el = fixture.nativeElement as HTMLElement;
    await settle();
  }

  async function settle() {
    fixture.detectChanges();
    await fixture.whenStable();
  }

  const text = (sel: string) =>
    el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim() ?? null;
  const updateButton = () => el.querySelector<HTMLButtonElement>('button.update');

  it('admin: versions, release notes and Update now', async () => {
    await open(updateInfo());
    expect(text('h2')).toBe('dctri 1.2.0 is available');
    expect(el.textContent).toContain('You’re running 1.1.0.');
    expect(el.textContent).toContain('Your data and settings are kept.');
    expect(el.querySelector<HTMLAnchorElement>('a.notes')!.href).toContain('/releases/tag/v1.2.0');
    expect(text('button.update')).toBe('Update now');
  });

  it('other users are sent to the admin', async () => {
    await open(updateInfo({ canUpdate: false }), false);
    expect(text('.ask')).toBe('Ask the admin to update dctri.');
    expect(updateButton()).toBeNull();
    expect(el.querySelector('.manual')).toBeNull();
  });

  it('pinned: the manual steps instead of Update now', async () => {
    await open(updateInfo({ canUpdate: false, reason: 'pinned' }));
    expect(text('.manual')).toContain('fixed version');
    expect(text('.manual')).toContain('DCTRI_IMAGE');
    expect(updateButton()).toBeNull();
  });

  it('an unknown reason still gets a sentence', async () => {
    await open(updateInfo({ canUpdate: false, reason: 'from_the_future' }));
    expect(text('.manual')).toContain('can’t be carried over');
  });

  it('says what has to finish first', async () => {
    await open(updateInfo());
    updateButton()!.click();
    await settle();
    expect(text('button.update')).toBe('Starting…');
    started.next({ kind: 'busy', what: 'scan' });
    await settle();
    expect(text('.problem')).toBe('A scan is running. Try again when it has finished.');
    expect(text('button.update')).toBe('Update now');
  });

  it('pulling: progress, and it can be closed', async () => {
    await open(updateInfo({ update: updateRun({ progress: { current: 30, total: 90 } }) }));
    expect(text('p[role=status]')).toBe('Downloading the new version… 33%');
    expect(ref.disableClose).toBe(false);
    expect(text('button.cancel')).toBe('Close');
  });

  it('replacing: can’t be closed; the same while dctri doesn’t answer', async () => {
    await open(updateInfo({ update: updateRun({ step: 'handover' }) }));
    expect(text('p[role=status]')).toBe('Restarting dctri…');
    expect(ref.disableClose).toBe(true);
    info.set(updateInfo({ update: updateRun() }));
    silent.set(true);
    await settle();
    expect(text('p[role=status]')).toBe('Restarting dctri…');
  });

  it('lost: how to look for the containers', async () => {
    await open(updateInfo({ update: updateRun({ step: 'waiting' }) }));
    lost.set(true);
    await settle();
    expect(text('h2')).toBe('dctri hasn’t come back');
    expect(text('.log')).toContain('-dctri-update');
    expect(ref.disableClose).toBe(false);
  });

  it('failed: the reason, the log and Try again, for the admin only', async () => {
    const update = updateRun({ status: 'rolled_back', error: 'It exited.', logTail: 'boom' });
    await open(updateInfo({ update }));
    expect(text('h2')).toBe('The update to 1.2.0 failed');
    expect(text('.failure')).toBe('It exited.');
    expect(text('.log')).toBe('boom');
    expect(text('button.update')).toBe('Try again');
  });
});
