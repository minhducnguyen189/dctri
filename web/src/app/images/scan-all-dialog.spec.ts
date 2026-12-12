import { TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { Subject } from 'rxjs';

import { ScanStatusService } from '../core/scans/scan-status.service';
import { EnqueueResult } from '../core/scans/scans.model';
import { ScanAllDialog } from './scan-all-dialog';

describe('ScanAllDialog', () => {
  let ref: { close: ReturnType<typeof vi.fn>; disableClose: boolean };
  let pending: Subject<EnqueueResult>;
  let scan: ReturnType<typeof vi.fn>;

  function render(ids: string[]) {
    ref = { close: vi.fn(), disableClose: false };
    scan = vi.fn(() => (pending = new Subject<EnqueueResult>()));
    TestBed.configureTestingModule({
      imports: [ScanAllDialog],
      providers: [
        { provide: MatDialogRef, useValue: ref },
        { provide: MAT_DIALOG_DATA, useValue: { ids } },
        { provide: ScanStatusService, useValue: { scan } },
      ],
    });
    const fixture = TestBed.createComponent(ScanAllDialog);
    fixture.detectChanges();
    return { fixture, el: fixture.nativeElement as HTMLElement };
  }

  const button = (el: HTMLElement, cls: string) =>
    el.querySelector(`button.${cls}`) as HTMLButtonElement;

  it('says how many tagged images it queues', () => {
    const { el } = render(['a', 'b', 'c']);
    expect(el.querySelector('h2')?.textContent).toBe('Scan all images?');
    expect(el.textContent).toContain('This queues 3 tagged images.');
  });

  it('uses the singular for one image', () => {
    expect(render(['a']).el.textContent).toContain('This queues 1 tagged image.');
  });

  it('queues exactly its ids, blocks closing while queuing, and closes with the result', () => {
    const { fixture, el } = render(['a', 'b']);
    button(el, 'confirm').click();
    fixture.detectChanges();
    expect(scan).toHaveBeenCalledWith(['a', 'b']);
    expect(ref.disableClose).toBe(true);
    expect(button(el, 'confirm').textContent?.trim()).toBe('Queuing…');
    button(el, 'cancel').click();
    button(el, 'confirm').click();
    expect(ref.close).not.toHaveBeenCalled();
    expect(scan).toHaveBeenCalledTimes(1);
    const ok: EnqueueResult = { kind: 'ok', jobs: [], missing: [] };
    pending.next(ok);
    expect(ref.close).toHaveBeenCalledWith(ok);
  });

  it('stays open with an error and lets the user try again', () => {
    const { fixture, el } = render(['a']);
    button(el, 'confirm').click();
    pending.next({ kind: 'failed', reason: 'unreachable' });
    fixture.detectChanges();
    expect(ref.close).not.toHaveBeenCalled();
    expect(ref.disableClose).toBe(false);
    expect(el.querySelector('app-banner[role="alert"]')?.textContent).toContain(
      'Couldn’t queue scans.',
    );
    expect(el.textContent).toContain('docker compose ps');
    expect(button(el, 'confirm').textContent?.trim()).toBe('Try again');
    button(el, 'confirm').click();
    expect(scan).toHaveBeenCalledTimes(2);
  });

  it('Cancel closes with nothing', () => {
    const { el } = render(['a']);
    button(el, 'cancel').click();
    expect(ref.close).toHaveBeenCalledWith();
  });
});
