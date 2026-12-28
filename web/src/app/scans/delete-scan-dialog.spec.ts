import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';

import { job } from '../core/scans/scans.fixtures';
import { ScanJob, scanUrl } from '../core/scans/scans.model';
import { DeleteScanDialog } from './delete-scan-dialog';

describe('DeleteScanDialog', () => {
  let fixture: ComponentFixture<DeleteScanDialog>;
  let http: HttpTestingController;
  let el: HTMLElement;
  let ref: { close: ReturnType<typeof vi.fn>; disableClose: boolean };

  async function open(scan: ScanJob, label = 'nginx:1.25.3') {
    ref = { close: vi.fn(), disableClose: false };
    await TestBed.configureTestingModule({
      imports: [DeleteScanDialog],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: MatDialogRef, useValue: ref },
        { provide: MAT_DIALOG_DATA, useValue: { scan, label } },
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(DeleteScanDialog);
    http = TestBed.inject(HttpTestingController);
    el = fixture.nativeElement as HTMLElement;
    await settle();
  }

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
    const r = http.expectOne(scanUrl(job().id));
    expect(r.request.method).toBe('DELETE');
    return r;
  }

  it('says a queued scan won’t run; Cancel comes first', async () => {
    await open(job({ status: 'queued' }));
    expect(text('h2')).toBe('Delete the queued scan of nginx:1.25.3?');
    expect(text('p')).toBe('It leaves the queue and won’t run.');
    expect(el.querySelector('button')).toBe(cancel());
    cancel().click();
    expect(ref.close).toHaveBeenCalledWith();
  });

  it('warns that a finished scan’s results are lost', async () => {
    await open(job({ status: 'succeeded' }));
    expect(text('h2')).toBe('Delete the scan of nginx:1.25.3?');
    expect(text('p')).toContain('Scan history and comparisons');
    expect(text('p')).toContain('can’t be undone');
  });

  it('while deleting: busy label, both buttons and closing disabled', async () => {
    await open(job());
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
    await open(job());
    (await clickConfirm()).flush({ error: 'not_found' }, { status: 404, statusText: 'x' });
    expect(ref.close).toHaveBeenCalledWith('gone');
  });

  it('409 closes with running: the scan started meanwhile', async () => {
    await open(job());
    (await clickConfirm()).flush({ error: 'scan_running' }, { status: 409, statusText: 'x' });
    expect(ref.close).toHaveBeenCalledWith('running');
  });

  it('shows the matching banner on failure, and can try again', async () => {
    await open(job());
    (await clickConfirm()).error(new ProgressEvent('error'));
    await settle();
    expect(text('app-banner')).toContain('Couldn’t reach the server.');
    expect(ref.disableClose).toBe(false);

    (await clickConfirm()).flush({ error: 'internal' }, { status: 500, statusText: 'x' });
    await settle();
    expect(text('app-banner')).toContain('Something went wrong on the server.');
    expect(ref.close).not.toHaveBeenCalled();
  });
});
