import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MatDialog } from '@angular/material/dialog';
import { Subject } from 'rxjs';

import { SCAN_POLL_MS } from '../core/scans/scans.model';
import { schedule, weekly } from '../core/schedules/schedules.fixtures';
import { Schedule } from '../core/schedules/schedules.model';
import { SCHEDULES_URL } from '../core/schedules/schedules.service';
import { typeSearch } from '../shared/table-search/testing';
import { DeleteScheduleDialog, DeleteScheduleDialogResult } from './delete-schedule-dialog';
import { ScheduleDialog, ScheduleDialogResult } from './schedule-dialog';
import { DUE_RELOAD_MS, MIN_DUE_RELOAD_MS, SchedulesPage } from './schedules-page';

describe('SchedulesPage', () => {
  let fixture: ComponentFixture<SchedulesPage>;
  let http: HttpTestingController;
  let el: HTMLElement;
  let closed: Subject<ScheduleDialogResult | DeleteScheduleDialogResult>;
  let open: ReturnType<typeof vi.fn>;
  const nightly = schedule();
  const db = weekly();
  const office = schedule({
    id: '0190a000-0000-7000-8000-000000000023',
    name: 'Office-hours',
    frequency: 'cron',
    time: '',
    cron: '0 9-17/4 * * MON-FRI',
    nextRun: '2026-12-08T13:00:00+01:00',
    lastRun: null,
  });

  beforeEach(async () => {
    closed = new Subject();
    open = vi.fn(() => ({ afterClosed: () => closed }));
    await TestBed.configureTestingModule({
      imports: [SchedulesPage],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: MatDialog, useValue: { open } },
      ],
    }).compileComponents();
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(SchedulesPage);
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

  async function flushList(...schedules: Schedule[]) {
    http.expectOne(SCHEDULES_URL).flush({ timezone: 'Europe/Berlin', schedules });
    await settle();
  }

  async function failList(status: number) {
    const r = http.expectOne(SCHEDULES_URL);
    if (status === 0) r.error(new ProgressEvent('error'));
    else r.flush({ error: 'internal' }, { status, statusText: 'x' });
    await settle();
  }

  const clean = (n: Element | null) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? null;
  const rows = () =>
    [...el.querySelectorAll('tbody tr')].map((tr) =>
      [...tr.querySelectorAll('td')].slice(0, 5).map(clean),
    );
  const names = () => rows().map((r) => r[0]);
  const banner = () => clean(el.querySelector('app-banner'));
  const button = (label: string) =>
    el.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`)!;
  const heading = () => el.querySelector('h1');
  const toggleOf = (name: string) =>
    el.querySelector<HTMLInputElement>(`input[aria-label="Enable ${name}"]`)!;

  async function close(result: ScheduleDialogResult | DeleteScheduleDialogResult) {
    closed.next(result);
    await settle();
  }

  it('loading: skeleton rows, and focus on the heading', async () => {
    expect(el.querySelector('[aria-busy="true"]')).not.toBeNull();
    expect(clean(el.querySelector('.sr-only'))).toBe('Loading schedules…');
    expect(document.activeElement).toBe(heading());
    await flushList();
  });

  it('content: what, when, next and last run, in the server’s timezone (AC 3)', async () => {
    await flushList(nightly, office, db);
    expect(clean(el.querySelector('p.muted'))).toBe(
      'Times are in Europe/Berlin, the server’s timezone.',
    );
    expect(rows()).toEqual([
      [
        'nightly',
        'Daily at 02:00',
        'All tagged images',
        '2026-12-09 02:00',
        '2026-12-08 02:00 13 ok / 1 failed',
      ],
      ['Office-hours', '0 9-17/4 * * MON-FRI', 'All tagged images', '2026-12-08 13:00', '—'],
      ['weekly-db', 'Weekly on Sunday at 03:30', 'postgres, redis', '—', '—'],
    ]);
    expect([toggleOf('nightly').checked, toggleOf('weekly-db').checked]).toEqual([true, false]);
  });

  it('empty: one New schedule button, in the card', async () => {
    await flushList();
    expect(clean(el.querySelector('.empty h2'))).toBe('No schedules yet.');
    expect(el.querySelectorAll('button.new').length).toBe(1);
  });

  it('error: banner by reason, and Try again reloads', async () => {
    await failList(500);
    expect(banner()).toContain('Couldn’t load schedules. Something went wrong on the server.');
    el.querySelector<HTMLButtonElement>('button.retry')!.click();
    await settle();
    await failList(0);
    expect(banner()).toContain('Couldn’t load schedules. The server didn’t respond.');
    el.querySelector<HTMLButtonElement>('button.retry')!.click();
    await settle();
    await flushList(nightly);
    expect(names()).toEqual(['nightly']);
  });

  it('create: opens the form; the new row is sorted in without a reload (AC 1)', async () => {
    await flushList(nightly, db);
    const trigger = el.querySelector<HTMLButtonElement>('button.new')!;
    trigger.click();
    expect(open).toHaveBeenCalledWith(
      ScheduleDialog,
      expect.objectContaining({
        data: { schedule: undefined, timezone: 'Europe/Berlin' },
        ariaLabelledBy: 'schedule-title',
        maxHeight: 'calc(100vh - 32px)',
      }),
    );
    await close(office);
    expect(names()).toEqual(['nightly', 'Office-hours', 'weekly-db']);
    expect(banner()).toBe('Schedule Office-hours created. Next run: 2026-12-08 13:00.');
    expect(document.activeElement).toBe(trigger);
  });

  it('create from the empty state: its button is gone, so focus goes to the heading', async () => {
    await flushList();
    el.querySelector<HTMLButtonElement>('button.new')!.click();
    await close(nightly);
    expect(names()).toEqual(['nightly']);
    expect(document.activeElement).toBe(heading());
  });

  it('create while the list has failed: reloads it', async () => {
    await failList(500);
    el.querySelector<HTMLButtonElement>('button.new')!.click();
    await close(nightly);
    await flushList(nightly);
    expect(names()).toEqual(['nightly']);
    expect(banner()).toContain('Schedule nightly created.');
  });

  it('edit: replaces the row, and focus stays on its Edit button (AC 4)', async () => {
    await flushList(nightly, office, db);
    button('Edit nightly').click();
    expect(open.mock.calls[0][1].data.schedule).toEqual(nightly);
    await close({ ...nightly, name: 'zz', enabled: false, nextRun: null });
    expect(names()).toEqual(['Office-hours', 'weekly-db', 'zz']);
    expect(rows()[2][3]).toBe('—');
    expect(banner()).toBe('Schedule zz saved. It’s disabled, so it won’t run.');
    expect(document.activeElement).toBe(button('Edit zz'));
  });

  it('edit of a deleted schedule: removes the row', async () => {
    await flushList(nightly, db);
    button('Edit nightly').click();
    await close('gone');
    expect(names()).toEqual(['weekly-db']);
    expect(banner()).toBe('Schedule nightly was already deleted.');
    expect(el.querySelector('app-banner')?.classList).toContain('info');
  });

  it('delete: removes the row and focuses the heading; Cancel changes nothing (AC 5)', async () => {
    await flushList(nightly, db);
    button('Delete weekly-db').click();
    expect(open).toHaveBeenCalledWith(
      DeleteScheduleDialog,
      expect.objectContaining({ data: { schedule: db }, role: 'alertdialog' }),
    );
    await close(undefined);
    expect(names().length).toBe(2);
    expect(banner()).toBeNull();
    expect(document.activeElement).toBe(button('Delete weekly-db'));

    closed = new Subject();
    button('Delete weekly-db').click();
    await close('deleted');
    expect(names()).toEqual(['nightly']);
    expect(banner()).toBe('Schedule weekly-db deleted.');
    expect(document.activeElement).toBe(heading());
  });

  async function toggle(name: string) {
    toggleOf(name).focus();
    toggleOf(name).click();
    await settle();
    expect(toggleOf(name).disabled).toBe(true);
    return http.expectOne((r) => r.method === 'PUT');
  }

  it('toggle: sends the row with enabled flipped and shows the new next run (AC 4)', async () => {
    await flushList(nightly, db);
    const r = await toggle('weekly-db');
    const { id, nextRun: _next, lastRun: _last, ...settings } = db;
    expect(r.request.url).toBe(`${SCHEDULES_URL}/${id}`);
    expect(r.request.body).toEqual({ ...settings, enabled: true });
    r.flush({ schedule: { ...db, enabled: true, nextRun: '2026-12-13T03:30:00+01:00' } });
    await settle();
    expect(rows()[1][3]).toBe('2026-12-13 03:30');
    expect(toggleOf('weekly-db').checked).toBe(true);
    expect(toggleOf('weekly-db').disabled).toBe(false);
  });

  it('toggle failure: goes back and says so', async () => {
    await flushList(nightly, db);
    (await toggle('weekly-db')).error(new ProgressEvent('error'));
    await settle();
    expect(toggleOf('weekly-db').checked).toBe(false);
    expect(banner()).toContain('Couldn’t enable weekly-db. The server didn’t respond.');
    (await toggle('nightly')).flush({ error: 'internal' }, { status: 500, statusText: 'x' });
    await settle();
    expect(toggleOf('nightly').checked).toBe(true);
    expect(banner()).toContain('Couldn’t disable nightly. Something went wrong on the server.');
  });

  it('toggle of a deleted schedule: removes the row', async () => {
    await flushList(nightly, db);
    (await toggle('nightly')).flush({ error: 'not_found' }, { status: 404, statusText: 'x' });
    await settle();
    expect(names()).toEqual(['weekly-db']);
    expect(banner()).toBe('Schedule nightly was already deleted.');
  });

  it('a failed run is marked; the others are not', async () => {
    const lastRun = { ...nightly.lastRun!, succeeded: 0, failed: 0 };
    await flushList(schedule({ lastRun: { ...lastRun, error: 'runtime_unavailable' } }), {
      ...db,
      lastRun,
    });
    expect(rows().map((r) => r[4])).toEqual([
      '2026-12-08 02:00 Failed: container runtime unreachable',
      '2026-12-08 02:00 No images to scan',
    ]);
    expect([...el.querySelectorAll('.sub')].map((s) => s.classList.contains('fail'))).toEqual([
      true,
      false,
    ]);
  });

  describe('live updates', () => {
    const run = (done: number, pending: number): Schedule =>
      schedule({ lastRun: { ...nightly.lastRun!, succeeded: done, failed: 0, pending } });
    const last = () => rows()[0][4];

    beforeEach(() => {
      vi.useFakeTimers({
        toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'],
      });
      vi.setSystemTime(new Date('2026-12-08T12:00:00+01:00'));
    });
    afterEach(() => {
      fixture.destroy();
      vi.useRealTimers();
    });

    it('polls while a run is active, and stops when it ends (AC 5)', async () => {
      await flushList(run(5, 9));
      expect(last()).toBe('2026-12-08 02:00 Running: 5 of 14 done');
      vi.advanceTimersByTime(SCAN_POLL_MS);
      await flushList(run(6, 8));
      expect(last()).toContain('Running: 6 of 14 done');
      vi.advanceTimersByTime(SCAN_POLL_MS);
      await flushList(run(14, 0));
      expect(last()).toContain('14 ok / 0 failed');
      vi.advanceTimersByTime(5 * SCAN_POLL_MS);
      http.expectNone(SCHEDULES_URL);
    });

    it('a failed poll keeps the rows and tries again', async () => {
      await flushList(run(5, 9));
      vi.advanceTimersByTime(SCAN_POLL_MS);
      await failList(500);
      expect(last()).toContain('Running: 5 of 14 done');
      expect(banner()).toBeNull();
      vi.advanceTimersByTime(SCAN_POLL_MS);
      await flushList(run(6, 8));
      expect(last()).toContain('Running: 6 of 14 done');
    });

    it('reloads after a run is due, and again if it isn’t recorded yet', async () => {
      const soon = schedule({ nextRun: '2026-12-08T12:01:00+01:00', lastRun: null });
      await flushList(soon, office);
      vi.advanceTimersByTime(60_000 + DUE_RELOAD_MS - 1);
      http.expectNone(SCHEDULES_URL);
      vi.advanceTimersByTime(1);
      await failList(0);
      vi.advanceTimersByTime(MIN_DUE_RELOAD_MS);
      await flushList(run(0, 2), office);
      expect(last()).toContain('Running: 0 of 2 done');
    });

    it('a browser clock that is ahead doesn’t cause rapid reloads', async () => {
      const past = schedule({ nextRun: '2026-12-08T11:00:00+01:00' });
      await flushList(past);
      vi.advanceTimersByTime(MIN_DUE_RELOAD_MS - 1);
      http.expectNone(SCHEDULES_URL);
      vi.advanceTimersByTime(1);
      await flushList(past);
    });

    it('doesn’t poll while a toggle is saving, and drops the poll in flight', async () => {
      await flushList(run(5, 9));
      vi.advanceTimersByTime(SCAN_POLL_MS);
      const poll = http.expectOne(SCHEDULES_URL);
      const put = await toggle('nightly');
      expect(poll.cancelled).toBe(true);
      vi.advanceTimersByTime(3 * SCAN_POLL_MS);
      http.expectNone(SCHEDULES_URL);
      put.flush({ schedule: { ...run(5, 9), enabled: false, nextRun: null } });
      await settle();
      vi.advanceTimersByTime(SCAN_POLL_MS);
      await flushList({ ...run(6, 8), enabled: false, nextRun: null });
      expect(toggleOf('nightly').checked).toBe(false);
    });

    it('a late answer doesn’t undo an edit or a delete', async () => {
      await flushList(run(5, 9), office);
      button('Edit nightly').click();
      vi.advanceTimersByTime(SCAN_POLL_MS);
      const first = http.expectOne(SCHEDULES_URL);
      await close({ ...run(5, 9), name: 'renamed' });
      expect(first.cancelled).toBe(true);

      closed = new Subject();
      button('Delete Office-hours').click();
      vi.advanceTimersByTime(SCAN_POLL_MS);
      const second = http.expectOne(SCHEDULES_URL);
      await close('deleted');
      expect(second.cancelled).toBe(true);
      expect(names()).toEqual(['renamed']);
    });
  });

  it('searches name, time and every repository, and drops the search on create', async () => {
    const many = weekly({ repositories: ['postgres', 'redis', 'mariadb'] });
    await flushList(nightly, office, many);
    const search = async (q: string) => {
      typeSearch(el, q);
      await settle();
      return names();
    };
    expect(await search('NIGHT')).toEqual(['nightly']);
    expect(await search('sunday')).toEqual(['weekly-db']);
    expect(await search('mariadb')).toEqual(['weekly-db']); // behind "and 1 more"
    expect(await search('zed')).toEqual([]);
    expect(clean(el.querySelector('.no-match .title'))).toBe('No schedules match “zed”.');
    el.querySelector<HTMLButtonElement>('button.new')!.click();
    await close(schedule({ id: '0190a000-0000-7000-8000-000000000029', name: 'new' }));
    expect(names()).toHaveLength(4);
  });
});
