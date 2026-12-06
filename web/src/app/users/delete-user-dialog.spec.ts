import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';

import { USERS_URL } from '../core/users/users.service';
import { DeleteUserDialog } from './delete-user-dialog';

describe('DeleteUserDialog', () => {
  let fixture: ComponentFixture<DeleteUserDialog>;
  let http: HttpTestingController;
  let el: HTMLElement;
  let ref: { close: ReturnType<typeof vi.fn>; disableClose: boolean };
  const bob = {
    id: '0190a000-0000-7000-8000-000000000003',
    username: 'bob',
    isAdmin: false,
    mustChangePassword: false,
    createdAt: '2026-12-08T09:12:03.120Z',
  };

  beforeEach(async () => {
    ref = { close: vi.fn(), disableClose: false };
    await TestBed.configureTestingModule({
      imports: [DeleteUserDialog],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: MatDialogRef, useValue: ref },
        { provide: MAT_DIALOG_DATA, useValue: { user: bob } },
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(DeleteUserDialog);
    http = TestBed.inject(HttpTestingController);
    el = fixture.nativeElement as HTMLElement;
    await settle();
  });

  afterEach(() => http.verify());

  async function settle() {
    fixture.detectChanges();
    await fixture.whenStable();
  }

  const text = (sel: string) =>
    el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim() ?? null;
  const cancel = () => el.querySelector<HTMLButtonElement>('button.cancel')!;
  const confirm = () => el.querySelector<HTMLButtonElement>('button.confirm')!;

  async function clickConfirm() {
    confirm().click();
    await settle();
    const r = http.expectOne(`${USERS_URL}/0190a000-0000-7000-8000-000000000003`);
    expect(r.request.method).toBe('DELETE');
    return r;
  }

  it('names the user in the title and body', () => {
    expect(text('h2')).toBe('Delete user “bob”?');
    expect(text('p')).toBe(
      'bob will be signed out everywhere immediately. Their past scans and actions stay in history.',
    );
    expect(text('button.confirm')).toBe('Delete user');
  });

  it('puts Cancel first, so first-tabbable autofocus lands on it; Cancel closes with undefined', () => {
    expect(el.querySelector('button')).toBe(cancel());
    cancel().click();
    expect(ref.close).toHaveBeenCalledWith();
  });

  it('while deleting: busy label, Cancel disabled, close disabled', async () => {
    const r = await clickConfirm();
    expect(text('button.confirm')).toBe('Deleting…');
    expect(confirm().getAttribute('aria-disabled')).toBe('true');
    expect(cancel().getAttribute('aria-disabled')).toBe('true');
    expect(ref.disableClose).toBe(true);
    cancel().click();
    confirm().click();
    expect(ref.close).not.toHaveBeenCalled();
    r.flush(null, { status: 204, statusText: 'No Content' });
  });

  it('204 closes with deleted', async () => {
    (await clickConfirm()).flush(null, { status: 204, statusText: 'No Content' });
    expect(ref.close).toHaveBeenCalledWith('deleted');
    expect(ref.disableClose).toBe(false);
  });

  it('404 closes with gone', async () => {
    (await clickConfirm()).flush({ error: 'not_found' }, { status: 404, statusText: 'x' });
    expect(ref.close).toHaveBeenCalledWith('gone');
  });

  it('shows the matching banner on failure and re-enables both buttons', async () => {
    (await clickConfirm()).error(new ProgressEvent('error'));
    await settle();
    expect(text('app-banner')).toContain('Couldn’t reach the server.');
    expect(confirm().getAttribute('aria-disabled')).toBeNull();
    expect(cancel().getAttribute('aria-disabled')).toBeNull();
    expect(ref.disableClose).toBe(false);

    (await clickConfirm()).flush({ error: 'internal' }, { status: 500, statusText: 'x' });
    await settle();
    expect(text('app-banner')).toContain('Something went wrong on the server.');

    (await clickConfirm()).flush({ error: 'cannot_delete_self' }, { status: 409, statusText: 'x' });
    await settle();
    expect(text('app-banner')).toBe('You can’t delete your own account.');
    expect(ref.close).not.toHaveBeenCalled();
  });
});
