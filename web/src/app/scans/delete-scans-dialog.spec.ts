import { TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { of } from 'rxjs';

import { job } from '../core/scans/scans.fixtures';
import { DeleteScanResult, ScanJob } from '../core/scans/scans.model';
import { ScansService } from '../core/scans/scans.service';
import { DeleteScansDialog } from './delete-scans-dialog';

describe('DeleteScansDialog', () => {
  const close = vi.fn();

  function render(answers: Record<string, DeleteScanResult>, ...jobs: ScanJob[]) {
    const remove = vi.fn((id: string) => of(answers[id]));
    TestBed.configureTestingModule({
      imports: [DeleteScansDialog],
      providers: [
        { provide: MatDialogRef, useValue: { close } },
        {
          provide: MAT_DIALOG_DATA,
          useValue: { scans: jobs.map((scan) => ({ scan, label: scan.imageRef, queued: '1 h' })) },
        },
        { provide: ScansService, useValue: { delete: remove } },
      ],
    });
    const fixture = TestBed.createComponent(DeleteScansDialog);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    const click = (cls: string) => {
      el.querySelector<HTMLButtonElement>(`button.${cls}`)!.click();
      fixture.detectChanges();
    };
    return { el, remove, click, text: () => el.textContent!.replace(/\s+/g, ' ') };
  }
  const queued = job({ id: '1', imageRef: 'nginx:1' });
  const done = job({ id: '2', imageRef: 'redis:7', status: 'succeeded' });
  const failed = job({ id: '3', imageRef: 'mongo:8', status: 'failed' });

  it('says what happens to queued and finished scans', () => {
    const d = render({}, queued, done, failed);
    expect(d.text()).toContain('Delete 3 scans?');
    expect(d.text()).toContain('1 queued scan leaves the queue and won’t run.');
    expect(d.text()).toContain('2 finished scans are deleted with all results.');
  });

  it('leaves out the permanent warning when all are queued', () => {
    expect(render({}, queued).text()).not.toContain('undone');
  });

  it('skips a scan that started, counts one already gone, and reports', () => {
    const d = render(
      { '1': { kind: 'running' }, '2': { kind: 'ok' }, '3': { kind: 'not-found' } },
      queued,
      done,
      failed,
    );
    d.click('confirm');
    expect(d.text()).toContain('Deleted 2 scans. Skipped 1.');
    expect(d.text()).toContain('nginx:1: it has started');
    d.click('done');
    expect(close).toHaveBeenCalledWith('changed');
  });

  it('stops when the server is lost', () => {
    const d = render({ '1': { kind: 'failed', reason: 'unreachable' } }, queued, done);
    d.click('confirm');
    expect(d.remove).toHaveBeenCalledTimes(1);
    expect(d.el.querySelector('[role=alert]')?.textContent).toContain('didn’t respond');
    expect(d.text()).toContain('2 not deleted.');
  });
});
