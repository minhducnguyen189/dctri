import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MatDialog } from '@angular/material/dialog';
import { Router, provideRouter } from '@angular/router';
import { Subject } from 'rxjs';

import { hexId, job } from '../core/scans/scans.fixtures';
import { ListScansResult, SCAN_POLL_MS } from '../core/scans/scans.model';
import { ScansService } from '../core/scans/scans.service';
import { typeSearch } from '../shared/table-search/testing';
import { DeleteScanDialogResult } from './delete-scan-dialog';
import { DeleteScansDialog } from './delete-scans-dialog';
import { ScansPage } from './scans-page';

describe('ScansPage', () => {
  let fixture: ComponentFixture<ScansPage>;
  let el: HTMLElement;
  let responses: Subject<ListScansResult>[];
  let list: ReturnType<typeof vi.fn>;
  let closed: Subject<DeleteScanDialogResult>;
  let open: ReturnType<typeof vi.fn>;

  async function create() {
    responses = [];
    open = vi.fn(() => {
      closed = new Subject<DeleteScanDialogResult>();
      return { afterClosed: () => closed };
    });
    list = vi.fn(() => {
      const s = new Subject<ListScansResult>();
      responses.push(s);
      return s;
    });
    await TestBed.configureTestingModule({
      imports: [ScansPage],
      providers: [
        provideRouter([]),
        { provide: ScansService, useValue: { list } },
        { provide: MatDialog, useValue: { open } },
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(ScansPage);
    el = fixture.nativeElement as HTMLElement;
    document.body.appendChild(el);
    fixture.detectChanges();
  }

  afterEach(() => {
    el.remove();
    vi.useRealTimers();
  });

  function answer(r: ListScansResult) {
    const s = responses.at(-1)!;
    s.next(r);
    s.complete();
    fixture.detectChanges();
    TestBed.tick();
  }
  const text = (sel: string) => el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim();
  const rows = () =>
    [...el.querySelectorAll('tbody tr:not(.errrow)')].map((tr) =>
      [...tr.querySelectorAll('td:not(.sel)')].map((td) =>
        td.textContent?.replace(/\s+/g, ' ').trim(),
      ),
    );

  describe('loading and errors', () => {
    beforeEach(create);

    it('shows skeleton rows while loading and focuses the heading', () => {
      expect(el.querySelector('[aria-busy=true]')).not.toBeNull();
      expect(text('[aria-busy=true] .sr-only')).toBe('Loading scan queue…');
      expect(document.activeElement).toBe(el.querySelector('h1'));
      expect(text('h1')).toBe('Scan queue');
    });

    it('shows the empty state', () => {
      answer({ kind: 'ok', active: [], recent: [] });
      expect(text('.empty h2')).toBe('No scans yet.');
      expect(text('.empty p')).toBe('Scan an image from the Images page and it shows up here.');
      expect(el.querySelector('.empty a')?.getAttribute('href')).toBe('/images');
    });

    it('shows an error with Try again', () => {
      answer({ kind: 'failed', reason: 'server' });
      expect(text('.load-error')).toContain('Couldn’t load the scan queue.');
      expect(text('.load-error')).toContain('docker compose logs dctri');
      el.querySelector<HTMLButtonElement>('button.retry')!.click();
      expect(list).toHaveBeenCalledTimes(2);
      answer({ kind: 'failed', reason: 'unreachable' });
      expect(text('.load-error')).toContain('docker compose ps');
    });
  });

  describe('content', () => {
    beforeEach(create);

    it('lists active jobs first, then recent, with who triggered them (AC 5, AC 6)', () => {
      answer({
        kind: 'ok',
        active: [
          job({
            id: '1',
            status: 'running',
            startedAt: new Date(Date.now() - 42_000).toISOString(),
          }),
          job({ id: '2', imageId: hexId('b'), imageRef: 'postgres:16.1' }),
        ],
        recent: [
          job({
            id: '3',
            imageRef: '',
            imageId: hexId('c'),
            status: 'succeeded',
            triggeredBy: null,
          }),
          job({
            id: '4',
            imageRef: 'redis:7.2',
            status: 'failed',
            trigger: 'schedule',
            triggeredBy: null,
            scheduleName: 'nightly',
            error: 'No such image',
          }),
        ],
      });
      const r = rows();
      expect(r.map((x) => [x[0], x[1], x[2]])).toEqual([
        ['nginx:1.25.3History', 'running', 'alice'],
        ['postgres:16.1History', 'queued', 'alice'],
        ['cccccccccccc', 'succeeded', '(deleted user)'],
        ['redis:7.2History', 'failed', 'schedule: nightly'],
      ]);
      // Story 014: tagged rows add a History link (its text joins the name above; CSS spaces it).
      const history = [...el.querySelectorAll<HTMLAnchorElement>('td.repo a.history')];
      expect(history.map((a) => [a.getAttribute('href'), a.getAttribute('aria-label')])).toEqual([
        ['/scans/history?repo=nginx', 'Scan history of nginx'],
        ['/scans/history?repo=postgres', 'Scan history of postgres'],
        ['/scans/history?repo=redis', 'Scan history of redis'],
      ]);
      expect(r[0][4]).toBe('0:42');
      expect(r[1][4]).toBe('—');
      expect(el.querySelectorAll('td.who.deleted')).toHaveLength(1);
      expect(el.querySelector('td.repo a')?.getAttribute('href')).toBe(`/images/${'a'.repeat(64)}`);
    });

    it('links finished jobs to their result page, but not queued or running ones', () => {
      answer({
        kind: 'ok',
        active: [job({ id: '1', status: 'running' }), job({ id: '2', imageRef: 'postgres:16.1' })],
        recent: [
          job({ id: '3', imageRef: '', imageId: hexId('c'), status: 'succeeded' }),
          job({ id: '4', imageRef: 'redis:7.2', status: 'failed', error: 'boom' }),
        ],
      });
      const links = [...el.querySelectorAll<HTMLAnchorElement>('td.view a:not(.log)')];
      expect(
        links.map((a) => [
          a.textContent?.trim(),
          a.getAttribute('href'),
          a.getAttribute('aria-label'),
        ]),
      ).toEqual([
        ['View', '/scans/3', 'View result for cccccccccccc'],
        ['View', '/scans/4', 'View result for redis:7.2'],
      ]);
      expect(el.querySelectorAll('tbody tr')[1].querySelector('td.view a')).toBeNull();
      expect(el.querySelector('thead th:last-child .sr-only')?.textContent).toBe('Actions');
    });

    it('opens a running scan’s log from its row or its Log link', () => {
      const go = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
      answer({
        kind: 'ok',
        active: [job({ id: '1', status: 'running' }), job({ id: '2', imageRef: 'postgres:16.1' })],
        recent: [],
      });
      const [running, queued] = [...el.querySelectorAll<HTMLElement>('tbody tr')];
      const link = running.querySelector<HTMLAnchorElement>('td.view a')!;
      expect([link.textContent?.trim(), link.getAttribute('href')]).toEqual(['Log', '/scans/1']);
      expect(link.getAttribute('aria-label')).toBe('Live log of nginx:1.25.3');
      running.querySelector<HTMLElement>('td.date')!.click();
      expect(go).toHaveBeenCalledWith(['/scans', '1']);
      go.mockClear();
      queued.querySelector<HTMLElement>('td.date')!.click();
      expect(go).not.toHaveBeenCalled();
    });

    it('opens the error row of a failed job', () => {
      answer({
        kind: 'ok',
        active: [],
        recent: [job({ id: '4', status: 'failed', error: 'No such image' })],
      });
      const btn = el.querySelector<HTMLButtonElement>('button.failed')!;
      expect(btn.title).toBe('No such image');
      btn.click();
      fixture.detectChanges();
      expect(text('tr.errrow pre')).toBe('No such image');
      expect(btn.getAttribute('aria-expanded')).toBe('true');
    });

    it('Refresh reloads and keeps the rows meanwhile', () => {
      answer({ kind: 'ok', active: [], recent: [job({ status: 'succeeded' })] });
      el.querySelector<HTMLButtonElement>('button.refresh')!.click();
      fixture.detectChanges();
      expect(list).toHaveBeenCalledTimes(2);
      expect(rows()).toHaveLength(1);
      answer({ kind: 'failed', reason: 'server' }); // a failed reload keeps the rows
      expect(rows()).toHaveLength(1);
    });
  });

  describe('delete', () => {
    const queued = job({ id: '2', imageRef: 'postgres:16.1' });
    const done = job({ id: '3', imageRef: 'redis:7.2', status: 'succeeded' });

    beforeEach(async () => {
      await create();
      answer({
        kind: 'ok',
        active: [job({ id: '1', status: 'running' }), queued],
        recent: [done],
      });
    });

    const buttons = () => [...el.querySelectorAll<HTMLButtonElement>('button.delete')];
    const names = () => rows().map((r) => r[0]);

    function close(r: DeleteScanDialogResult) {
      closed.next(r);
      closed.complete();
      fixture.detectChanges();
      TestBed.tick();
    }

    it('is offered for queued and finished scans, not running ones', () => {
      expect(buttons().map((b) => b.getAttribute('aria-label'))).toEqual([
        'Delete scan of postgres:16.1',
        'Delete scan of redis:7.2',
      ]);
    });

    it('removes the row at once, says so, reloads and focuses the heading', () => {
      el.querySelector<HTMLButtonElement>('button.refresh')!.click(); // its answer would be stale
      const stale = responses.at(-1)!;
      buttons()[0].click();
      expect(open.mock.calls[0][1].data).toEqual({ scan: queued, label: 'postgres:16.1' });
      close('deleted');
      expect(names()).toEqual(['nginx:1.25.3History', 'redis:7.2History']);
      expect(text('app-banner[role=status]')).toBe('Scan of postgres:16.1 deleted.');
      expect(stale.observed).toBe(false);
      expect(list).toHaveBeenCalledTimes(3);
      expect(document.activeElement).toBe(el.querySelector('h1'));
    });

    it('says when the scan was already deleted', () => {
      buttons()[1].click();
      close('gone');
      expect(names()).toHaveLength(2);
      expect(text('app-banner[role=status]')).toBe('Scan of redis:7.2 was already deleted.');
    });

    it('keeps the row and explains when the scan started running', () => {
      buttons()[0].click();
      close('running');
      expect(names()).toHaveLength(3);
      expect(text('app-banner[role=status]')).toBe(
        'Scan of postgres:16.1 has started. You can delete it once it finishes.',
      );
      expect(list).toHaveBeenCalledTimes(2);
    });

    it('Cancel changes nothing and returns focus to the button', () => {
      const b = buttons()[0];
      b.click();
      close(undefined);
      expect(names()).toHaveLength(3);
      expect(el.querySelector('app-banner')).toBeNull();
      expect(list).toHaveBeenCalledTimes(1);
      expect(document.activeElement).toBe(b);
    });
  });

  describe('delete selected', () => {
    const queued = job({ id: '2', imageRef: 'postgres:16.1' });
    const done = job({ id: '3', imageRef: 'redis:7.2', status: 'succeeded' });
    const failed = job({ id: '4', imageRef: 'redis:7.0', status: 'failed' });
    const running = job({ id: '1', status: 'running' });

    beforeEach(async () => {
      await create();
      answer({ kind: 'ok', active: [running, queued], recent: [done, failed] });
    });

    const boxes = () => [...el.querySelectorAll<HTMLInputElement>('tbody input.cb')];
    const header = () => el.querySelector<HTMLInputElement>('thead input.cb')!;
    const bar = () => text('app-selection-bar .text');
    const press = (e: HTMLElement) => {
      e.click();
      fixture.detectChanges();
    };
    const del = () => el.querySelector<HTMLButtonElement>('button.delete-selected')!;

    it('shows the bar only once something is ticked, and never ticks a running scan', () => {
      expect(boxes()).toHaveLength(3);
      expect(del()).toBeNull();
      press(header());
      expect(bar()).toBe('3 scans selected');
      expect(header().checked).toBe(true);
      press(boxes()[0]);
      expect(bar()).toBe('2 scans selected');
      expect(header().indeterminate).toBe(true);
      press(el.querySelector<HTMLElement>('button.clear-selection')!);
      expect(del()).toBeNull();
      expect(document.activeElement).toBe(el.querySelector('h1'));
    });

    it('select all takes only the rows the search shows', () => {
      typeSearch(el, 'redis');
      fixture.detectChanges();
      press(header());
      expect(fixture.componentInstance.selected()).toEqual([done, failed]);
    });

    it('drops a ticked scan once it starts running', () => {
      press(boxes()[0]);
      press(boxes()[1]);
      fixture.componentInstance.load();
      answer({ kind: 'ok', active: [{ ...queued, status: 'running' }], recent: [done] });
      expect(fixture.componentInstance.selected()).toEqual([done]);
    });

    it('opens the dialog with the ticked scans, then reloads and focuses the heading', () => {
      press(boxes()[0]);
      press(boxes()[1]);
      press(del());
      expect(open.mock.calls[0][0]).toBe(DeleteScansDialog);
      const data = open.mock.calls[0][1].data.scans as { scan: unknown; label: string }[];
      expect(data.map((d) => [d.scan, d.label])).toEqual([
        [queued, 'postgres:16.1'],
        [done, 'redis:7.2'],
      ]);
      (closed as Subject<unknown>).next('changed');
      expect(list).toHaveBeenCalledTimes(2);
      expect(document.activeElement).toBe(el.querySelector('h1'));
    });

    it('Cancel keeps the ticks and returns focus to Delete', () => {
      press(boxes()[0]);
      press(del());
      closed.next(undefined);
      expect(list).toHaveBeenCalledTimes(1);
      expect(bar()).toBe('1 scan selected');
      expect(document.activeElement).toBe(del());
    });
  });

  it('polls every 2 s while a job is active and stops when none are', async () => {
    vi.useFakeTimers();
    await create();
    answer({ kind: 'ok', active: [job({ status: 'queued' })], recent: [] });
    vi.advanceTimersByTime(SCAN_POLL_MS);
    expect(list).toHaveBeenCalledTimes(2);
    answer({ kind: 'ok', active: [], recent: [job({ status: 'succeeded' })] });
    vi.advanceTimersByTime(SCAN_POLL_MS * 3);
    expect(list).toHaveBeenCalledTimes(2);
  });

  it('searches image, status and who triggered it, and keeps the search over a poll', async () => {
    await create();
    const active = [job({ id: '1', status: 'running', imageRef: 'nginx:1.25.3' })];
    const recent = [
      job({
        id: '2',
        status: 'failed',
        imageRef: 'redis:7.2',
        trigger: 'schedule',
        scheduleName: 'nightly',
      }),
    ];
    answer({ kind: 'ok', active, recent });
    const search = (q: string) => {
      typeSearch(el, q);
      fixture.detectChanges();
      return [...el.querySelectorAll('td.repo > a:first-child')].map((a) => a.textContent);
    };
    expect(search('NGINX')).toEqual(['nginx:1.25.3']);
    expect(search('failed')).toEqual(['redis:7.2']);
    expect(search('night')).toEqual(['redis:7.2']);
    expect(text('.count')).toBe('1 of 2 scans');
    fixture.componentInstance.refresh();
    answer({ kind: 'ok', active, recent });
    expect(el.querySelector<HTMLInputElement>('input[type=search]')!.value).toBe('night');
    expect(rows()).toHaveLength(1);
  });
});
