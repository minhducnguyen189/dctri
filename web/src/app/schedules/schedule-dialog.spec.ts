import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';

import { IMAGES_URL } from '../core/images/images.model';
import { schedule, weekly } from '../core/schedules/schedules.fixtures';
import { SCHEDULES_URL } from '../core/schedules/schedules.service';
import { ScheduleDialog, ScheduleDialogData } from './schedule-dialog';

describe('ScheduleDialog', () => {
  let fixture: ComponentFixture<ScheduleDialog>;
  let http: HttpTestingController;
  let el: HTMLElement;
  let ref: { close: ReturnType<typeof vi.fn>; disableClose: boolean };

  async function open(data: Partial<ScheduleDialogData> = {}) {
    ref = { close: vi.fn(), disableClose: false };
    await TestBed.configureTestingModule({
      imports: [ScheduleDialog],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: MatDialogRef, useValue: ref },
        { provide: MAT_DIALOG_DATA, useValue: { timezone: 'Europe/Berlin', ...data } },
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(ScheduleDialog);
    http = TestBed.inject(HttpTestingController);
    el = fixture.nativeElement as HTMLElement;
    document.body.appendChild(el);
    await settle();
  }

  afterEach(() => {
    http.verify();
    el.remove();
  });

  async function settle() {
    fixture.detectChanges();
    await fixture.whenStable();
  }

  const text = (sel: string) =>
    el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim() ?? null;
  const field = <T extends HTMLElement = HTMLInputElement>(id: string) =>
    el.querySelector<T>(`#sc-${id}`)!;
  const labels = () => [...el.querySelectorAll('.label')].map((l) => l.textContent?.trim());

  async function type(id: string, value: string) {
    field(id).value = value;
    field(id).dispatchEvent(new Event('input'));
    await settle();
  }

  async function choose(id: string, option: string) {
    const select = field<HTMLSelectElement>(id);
    select.selectedIndex = [...select.options].findIndex((o) => o.text.trim() === option);
    select.dispatchEvent(new Event('change'));
    await settle();
  }

  async function save() {
    el.querySelector<HTMLButtonElement>('button.submit')!.click();
    await settle();
  }

  async function flushImages(...repos: string[]) {
    http.expectOne(IMAGES_URL).flush({
      images: repos.map((repository) => ({
        id: repository,
        tags: [{ repository, tag: '1' }],
        size: 1,
        created: null,
        containers: 0,
      })),
    });
    await settle();
  }

  it('new: starts daily at 02:00, all images, enabled (AC 1)', async () => {
    await open();
    expect(text('h2')).toBe('New schedule');
    expect(labels()).toEqual(['Name', 'Frequency', 'Time', 'Scope']);
    expect(text('#sc-time-hint')).toBe('In Europe/Berlin, the server’s timezone');
    await type('name', ' nightly ');
    await save();
    const r = http.expectOne(SCHEDULES_URL);
    expect(r.request.method).toBe('POST');
    expect(r.request.body).toEqual({
      name: 'nightly',
      frequency: 'daily',
      time: '02:00',
      weekday: null,
      cron: '',
      scope: 'all',
      repositories: [],
      enabled: true,
    });
    r.flush({ schedule: schedule() }, { status: 201, statusText: 'x' });
    expect(ref.close).toHaveBeenCalledWith(schedule());
  });

  it('shows the fields of each frequency and keeps hidden values', async () => {
    await open();
    await type('time', '05:15');
    await choose('frequency', 'Custom cron');
    expect(labels()).toEqual(['Name', 'Frequency', 'Cron expression', 'Scope']);
    expect(text('#sc-cron-hint')).toBe(
      'minute hour day month weekday, for example 0 */6 * * *. Times are in Europe/Berlin.',
    );
    await type('cron', '0 */6 * * *');
    await choose('frequency', 'Weekly');
    expect(labels()).toEqual(['Name', 'Frequency', 'Day', 'Time', 'Scope']);
    expect(field('time').value).toBe('05:15');
    await choose('weekday', 'Tuesday');
    await type('name', 'w');
    await save();
    const r = http.expectOne(SCHEDULES_URL);
    expect(r.request.body).toMatchObject({
      frequency: 'weekly',
      time: '05:15',
      weekday: 2,
      cron: '',
    });
    r.flush({ error: 'internal' }, { status: 500, statusText: 'x' });
    await choose('frequency', 'Custom cron');
    expect(field('cron').value).toBe('0 */6 * * *');
  });

  it('edit: prefilled, with its repositories, and saves with PUT (AC 4)', async () => {
    const s = weekly();
    await open({ schedule: s });
    await flushImages('nginx', 'postgres');
    expect(text('h2')).toBe('Edit schedule');
    expect(field('name').value).toBe('weekly-db');
    expect(field<HTMLSelectElement>('weekday').selectedOptions[0].text.trim()).toBe('Sunday');
    expect(field('time').value).toBe('03:30');
    expect(text('#sc-repositories legend')).toBe('Repositories 2 selected');
    field('repositories').querySelectorAll<HTMLInputElement>('input')[0].click(); // nginx
    await settle();
    await save();
    const r = http.expectOne(`${SCHEDULES_URL}/${s.id}`);
    expect(r.request.method).toBe('PUT');
    const { id: _id, nextRun: _next, lastRun: _last, ...settings } = s;
    expect(r.request.body).toEqual({ ...settings, repositories: ['nginx', 'postgres', 'redis'] });
    r.flush({ error: 'not_found' }, { status: 404, statusText: 'x' });
    expect(ref.close).toHaveBeenCalledWith('gone');
  });

  it('missing values: messages after Save, focus on the first, nothing sent', async () => {
    await open();
    await type('time', '');
    await choose('scope', 'Selected repositories');
    await flushImages('nginx');
    expect(el.querySelector('.errtext')).toBeNull();
    await save();
    expect(text('#sc-name-error')).toBe('Enter a name');
    expect(text('#sc-time-error')).toBe('Enter a time as HH:MM');
    expect(text('#sc-repositories-error')).toBe('Select at least one repository');
    expect(document.activeElement).toBe(field('name'));

    await type('name', 'x');
    await type('time', '01:00');
    expect(el.querySelector('#sc-name-error')).toBeNull();
    await save();
    expect(document.activeElement).toBe(field('repositories').querySelector('input'));

    await choose('scope', 'All tagged images');
    expect(el.querySelector('.errtext')).toBeNull();
    expect(el.querySelector<HTMLElement>('app-repository-picker')!.hidden).toBe(true);
    await choose('frequency', 'Custom cron');
    await save();
    expect(text('#sc-cron-error')).toBe('Enter a cron expression');
  });

  it('invalid cron: the server’s message under the field, focused, until it changes (AC 2)', async () => {
    await open();
    await type('name', 'custom');
    await choose('frequency', 'Custom cron');
    await type('cron', '0 25 * * *');
    await save();
    const msg = 'Invalid cron expression: hour must be 0–23';
    http
      .expectOne(SCHEDULES_URL)
      .flush({ error: 'validation', fields: { cron: msg } }, { status: 400, statusText: 'x' });
    await settle();
    expect(text('#sc-cron-error')).toBe(msg);
    expect(field('cron').getAttribute('aria-invalid')).toBe('true');
    expect(document.activeElement).toBe(field('cron'));
    expect(ref.close).not.toHaveBeenCalled();
    await type('cron', '0 2 * * *');
    expect(el.querySelector('#sc-cron-error')).toBeNull();
  });

  it('while saving: fields and closing are locked', async () => {
    await open();
    await type('name', 'nightly');
    await save();
    expect(text('button.submit')).toBe('Saving…');
    expect(ref.disableClose).toBe(true);
    expect(field('name').readOnly).toBe(true);
    expect(field<HTMLSelectElement>('scope').disabled).toBe(true);
    el.querySelector<HTMLButtonElement>('button.cancel')!.click();
    await save();
    expect(ref.close).not.toHaveBeenCalled();
    http.expectOne(SCHEDULES_URL).error(new ProgressEvent('error'));
    await settle();
    expect(text('app-banner')).toContain('Couldn’t reach the server.');
    expect(ref.disableClose).toBe(false);
    expect(field('name').value).toBe('nightly');
    expect(field('name').readOnly).toBe(false);
    expect(field<HTMLSelectElement>('scope').disabled).toBe(false);
  });

  it('server error, and field errors the form can’t place, show the banner', async () => {
    await open({ timezone: null });
    expect(text('#sc-time-hint')).toBe('In the server’s timezone');
    await type('name', 'nightly');
    for (const [status, body] of [
      [500, { error: 'internal' }],
      [400, { error: 'validation', fields: {} }],
    ] as const) {
      await save();
      http.expectOne(SCHEDULES_URL).flush(body, { status, statusText: 'x' });
      await settle();
      expect(text('app-banner')).toContain('Something went wrong on the server.');
    }
  });
});
