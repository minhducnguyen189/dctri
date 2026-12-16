import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { Subject } from 'rxjs';

import { hexId, job } from '../core/scans/scans.fixtures';
import { ListScansResult, SCAN_POLL_MS } from '../core/scans/scans.model';
import { ScansService } from '../core/scans/scans.service';
import { ScansPage } from './scans-page';

describe('ScansPage', () => {
  let fixture: ComponentFixture<ScansPage>;
  let el: HTMLElement;
  let responses: Subject<ListScansResult>[];
  let list: ReturnType<typeof vi.fn>;

  async function create() {
    responses = [];
    list = vi.fn(() => {
      const s = new Subject<ListScansResult>();
      responses.push(s);
      return s;
    });
    await TestBed.configureTestingModule({
      imports: [ScansPage],
      providers: [provideRouter([]), { provide: ScansService, useValue: { list } }],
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
      [...tr.querySelectorAll('td')].map((td) => td.textContent?.replace(/\s+/g, ' ').trim()),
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
      const links = [...el.querySelectorAll<HTMLAnchorElement>('td.view a')];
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
      expect(el.querySelectorAll('tbody tr')[0].querySelector('td.view a')).toBeNull();
      expect(el.querySelector('thead th:last-child .sr-only')?.textContent).toBe('Result');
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
});
