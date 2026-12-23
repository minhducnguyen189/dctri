import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';

import { weekly } from '../core/schedules/schedules.fixtures';
import { SCHEDULES_URL } from '../core/schedules/schedules.service';
import { DeleteScheduleDialog } from './delete-schedule-dialog';

describe('DeleteScheduleDialog', () => {
  let fixture: ComponentFixture<DeleteScheduleDialog>;
  let http: HttpTestingController;
  let el: HTMLElement;
  let ref: { close: ReturnType<typeof vi.fn>; disableClose: boolean };
  const schedule = weekly();

  beforeEach(async () => {
    ref = { close: vi.fn(), disableClose: false };
    await TestBed.configureTestingModule({
      imports: [DeleteScheduleDialog],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: MatDialogRef, useValue: ref },
        { provide: MAT_DIALOG_DATA, useValue: { schedule } },
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(DeleteScheduleDialog);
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
    const r = http.expectOne(`${SCHEDULES_URL}/${schedule.id}`);
    expect(r.request.method).toBe('DELETE');
    return r;
  }

  it('names the schedule and says past scans stay (AC 5); Cancel comes first', () => {
    expect(text('h2')).toBe('Delete schedule “weekly-db”?');
    expect(text('p')).toBe('It will stop running. Scans it already triggered stay in history.');
    expect(text('button.confirm')).toBe('Delete');
    expect(el.querySelector('button')).toBe(cancel());
    cancel().click();
    expect(ref.close).toHaveBeenCalledWith();
  });

  it('while deleting: busy label, both buttons and closing disabled', async () => {
    const r = await clickConfirm();
    expect(text('button.confirm')).toBe('Deleting…');
    expect(confirm().getAttribute('aria-disabled')).toBe('true');
    expect(cancel().getAttribute('aria-disabled')).toBe('true');
    expect(ref.disableClose).toBe(true);
    cancel().click();
    confirm().click();
    expect(ref.close).not.toHaveBeenCalled();
    r.flush(null, { status: 204, statusText: 'No Content' });
    expect(ref.close).toHaveBeenCalledWith('deleted');
    expect(ref.disableClose).toBe(false);
  });

  it('404 closes with gone', async () => {
    (await clickConfirm()).flush({ error: 'not_found' }, { status: 404, statusText: 'x' });
    expect(ref.close).toHaveBeenCalledWith('gone');
  });

  it('shows the matching banner on failure, and can try again', async () => {
    (await clickConfirm()).error(new ProgressEvent('error'));
    await settle();
    expect(text('app-banner')).toContain('Couldn’t reach the server.');
    expect(confirm().getAttribute('aria-disabled')).toBeNull();
    expect(ref.disableClose).toBe(false);

    (await clickConfirm()).flush({ error: 'internal' }, { status: 500, statusText: 'x' });
    await settle();
    expect(text('app-banner')).toContain('Something went wrong on the server.');
    expect(ref.close).not.toHaveBeenCalled();
  });
});
