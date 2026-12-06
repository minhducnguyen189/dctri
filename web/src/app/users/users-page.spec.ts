import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MatDialog } from '@angular/material/dialog';
import { Subject } from 'rxjs';

import { UserRow } from '../core/users/users.model';
import { USERS_URL } from '../core/users/users.service';
import { CreateUserDialog } from './create-user-dialog';
import { UsersPage } from './users-page';

describe('UsersPage', () => {
  let fixture: ComponentFixture<UsersPage>;
  let http: HttpTestingController;
  let el: HTMLElement;
  let closed: Subject<UserRow | undefined>;
  let open: ReturnType<typeof vi.fn>;

  const admin = {
    id: 1,
    username: 'admin',
    isAdmin: true,
    mustChangePassword: false,
    createdAt: '2026-12-06T09:12:03.120Z',
  };
  const alice = {
    id: 2,
    username: 'alice',
    isAdmin: false,
    mustChangePassword: false,
    createdAt: '2026-12-07T10:00:00.000Z',
  };
  const bob = {
    id: 3,
    username: 'bob',
    isAdmin: false,
    mustChangePassword: true,
    createdAt: '2026-12-08T11:00:00.000Z',
  };

  beforeEach(async () => {
    closed = new Subject();
    open = vi.fn(() => ({ afterClosed: () => closed }));
    await TestBed.configureTestingModule({
      imports: [UsersPage],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: MatDialog, useValue: { open } },
      ],
    }).compileComponents();
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(UsersPage);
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
  }

  async function flushList(users: object[] | null, status = 200) {
    const req = http.expectOne(USERS_URL);
    if (status === 0) req.error(new ProgressEvent('error'));
    else if (status === 200) req.flush({ users });
    else req.flush({ error: 'internal' }, { status, statusText: 'x' });
    await settle();
  }

  /** Each row as [username, ...chip labels, created date]. */
  const rows = () =>
    [...el.querySelectorAll('tbody tr')].map((tr) => [
      tr.querySelector('strong')?.textContent?.trim(),
      ...[...tr.querySelectorAll('app-status-chip')].map((c) => c.textContent?.trim()),
      tr.querySelector('time')?.textContent?.trim(),
    ]);
  const banners = () =>
    [...el.querySelectorAll('app-banner')].map((b) => b.textContent?.replace(/\s+/g, ' ').trim());

  it('loading: skeleton rows, aria-busy, focus on the heading', () => {
    expect(el.querySelector('[aria-busy="true"]')).not.toBeNull();
    expect(el.querySelectorAll('.skel').length).toBe(6);
    expect(document.activeElement).toBe(el.querySelector('h1'));
    http.expectOne(USERS_URL).flush({ users: [] });
  });

  it('content: username, chips and yyyy-MM-dd created date (AC 1)', async () => {
    await flushList([admin, alice, bob]);
    expect(rows()).toEqual([
      ['admin', 'admin', '2026-12-06'],
      ['alice', '2026-12-07'],
      ['bob', 'Must change password', '2026-12-08'],
    ]);
    expect(el.querySelector('time')?.getAttribute('datetime')).toBe(admin.createdAt);
    expect(el.querySelector('[aria-busy]')).toBeNull();
    expect(el.textContent).not.toContain('Delete');
  });

  it('error: banner by reason, and Try again reloads', async () => {
    await flushList(null, 500);
    expect(banners()[0]).toContain('Couldn’t load users. Something went wrong on the server.');
    el.querySelector<HTMLButtonElement>('button.retry')!.click();
    await settle();
    await flushList(null, 0);
    expect(banners()[0]).toContain('Couldn’t load users. The server didn’t respond.');
    el.querySelector<HTMLButtonElement>('button.retry')!.click();
    await settle();
    await flushList([admin]);
    expect(rows().length).toBe(1);
  });

  it('Create user opens the dialog; a created user reloads the list and shows the banner (AC 2)', async () => {
    await flushList([admin, alice]);
    el.querySelector<HTMLButtonElement>('button.create')!.click();
    expect(open).toHaveBeenCalledWith(
      CreateUserDialog,
      expect.objectContaining({ ariaLabelledBy: 'create-user-title', restoreFocus: true }),
    );
    closed.next(bob);
    await settle();
    await flushList([admin, alice, bob]);
    expect(banners()).toEqual([
      'User bob created. Share the initial password with them — they’ll choose their own when they first sign in.',
    ]);
    expect(el.querySelector('app-banner')?.getAttribute('role')).toBe('status');
    expect(rows().length).toBe(3);
  });

  it('Cancel changes nothing; the next Create user clears an old banner', async () => {
    await flushList([admin]);
    el.querySelector<HTMLButtonElement>('button.create')!.click();
    closed.next(bob);
    await settle();
    await flushList([admin, bob]);
    expect(banners().length).toBe(1);
    el.querySelector<HTMLButtonElement>('button.create')!.click();
    closed.next(undefined);
    await settle();
    http.expectNone(USERS_URL);
    expect(banners().length).toBe(0);
  });

  it('a failed reload after create keeps the created banner above the error', async () => {
    await flushList([admin]);
    el.querySelector<HTMLButtonElement>('button.create')!.click();
    closed.next(bob);
    await settle();
    await flushList(null, 500);
    const b = banners();
    expect(b[0]).toContain('User bob created.');
    expect(b[1]).toContain('Couldn’t load users.');
  });
});
