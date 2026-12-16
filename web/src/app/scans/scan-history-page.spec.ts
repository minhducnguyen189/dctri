import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { Subject } from 'rxjs';

import { hexId, job } from '../core/scans/scans.fixtures';
import { SCAN_POLL_MS, ScanHistoryResult, ScanJob } from '../core/scans/scans.model';
import { ScansService } from '../core/scans/scans.service';
import { COMPARE_SOON, NEED_TWO_SCANS, ScanHistoryPage } from './scan-history-page';

@Component({ template: 'result' })
class StubResultPage {}

const id = (n: number) => `0190a000-0000-7000-8000-00000000000${n}`;
const counts = { critical: 3, high: 18, medium: 41, low: 77, unknown: 1 };

function succeeded(n: number, over: Partial<ScanJob> = {}): ScanJob {
  return job({
    id: id(n),
    status: 'succeeded',
    startedAt: '2026-12-07T10:14:20.000Z',
    finishedAt: `2026-12-0${n}T10:15:00.000Z`,
    counts,
    ...over,
  });
}

describe('ScanHistoryPage', () => {
  let harness: RouterTestingHarness;
  let el: HTMLElement;
  let responses: Subject<ScanHistoryResult>[];
  let history: ReturnType<typeof vi.fn>;

  async function open(url = '/scans/history?repo=nginx') {
    responses = [];
    history = vi.fn(() => {
      const s = new Subject<ScanHistoryResult>();
      responses.push(s);
      return s;
    });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          { path: 'scans/history', component: ScanHistoryPage },
          { path: 'scans/:id', component: StubResultPage },
        ]),
        { provide: ScansService, useValue: { history } },
      ],
    });
    harness = await RouterTestingHarness.create();
    document.body.appendChild(harness.fixture.nativeElement);
    await harness.navigateByUrl(url, ScanHistoryPage);
    el = harness.routeNativeElement!;
  }

  afterEach(() => {
    (harness?.fixture.nativeElement as HTMLElement | undefined)?.remove();
    vi.useRealTimers();
  });

  function answer(r: ScanHistoryResult) {
    const s = responses.at(-1)!;
    s.next(r);
    s.complete();
    harness.detectChanges();
    TestBed.tick();
  }
  const ok = (scans: ScanJob[]): ScanHistoryResult => ({ kind: 'ok', repository: 'nginx', scans });
  const text = (sel: string) => el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim();
  const rows = () =>
    [...el.querySelectorAll('tbody tr')].map((tr) =>
      [...tr.querySelectorAll('td')].map((td) => td.textContent?.replace(/\s+/g, ' ').trim()),
    );
  const compare = () => el.querySelector<HTMLButtonElement>('.compare-btn');

  it('asks for the repository, shows a skeleton and focuses the heading', async () => {
    await open('/scans/history?repo=ghcr.io%2Facme%2Fapi');
    expect(history).toHaveBeenCalledWith('ghcr.io/acme/api');
    expect(el.querySelector('[aria-busy=true]')).not.toBeNull();
    expect(text('h1 .sr-only')).toBe('Loading scan history…');
    expect(document.activeElement).toBe(el.querySelector('h1'));
  });

  it('lists every scan newest first with date, tag, image ID, severity, trigger and status', async () => {
    await open();
    answer(
      ok([
        job({ id: id(9), imageRef: 'nginx:1.27.3', imageId: hexId('b'), status: 'running' }),
        succeeded(8, {
          imageRef: 'nginx:1.27.3',
          imageId: hexId('b'),
          trigger: 'upgrade',
          triggeredBy: 'admin',
        }),
        succeeded(7, { trigger: 'schedule', triggeredBy: null, scheduleName: 'nightly' }),
        job({
          id: id(6),
          status: 'failed',
          finishedAt: '2026-12-06T14:02:00.000Z',
          triggeredBy: null,
        }),
      ]),
    );
    expect(text('h1')).toBe('nginx');
    expect(text('.crumbs')).toBe('Scans›nginx');
    const r = rows();
    expect(r).toHaveLength(4);
    expect(r[0].slice(1, 3)).toEqual(['1.27.3', 'b'.repeat(12)]);
    expect(r[0][3]).toBe('—');
    expect(r[0][4]).toBe('alice');
    expect(r[0][5]).toBe('running');
    expect(r[1][3]).toContain('3 critical, 18 high');
    expect(r[1][4]).toBe('upgrade: admin');
    expect(r[2][1]).toBe('1.25.3');
    expect(r[2][4]).toBe('schedule: nightly');
    expect(r[3][4]).toBe('(deleted user)');
    expect(r[3][5]).toBe('failed');
  });

  it('dates a finished scan by finishedAt and an active one by queuedAt', async () => {
    await open();
    answer(ok([job({ id: id(2), status: 'queued' }), succeeded(1)]));
    const times = [...el.querySelectorAll('tbody time')].map((t) => t.getAttribute('datetime'));
    expect(times).toEqual(['2026-12-12T10:14:00.000Z', '2026-12-01T10:15:00.000Z']);
  });

  it('opens the scan result from the date link and from a click on the row', async () => {
    await open();
    answer(ok([succeeded(2), succeeded(1)]));
    const router = TestBed.inject(Router);
    const navigate = vi.spyOn(router, 'navigate');

    expect(el.querySelector('tbody tr a')?.getAttribute('href')).toBe(`/scans/${id(2)}`);
    (el.querySelectorAll('tbody tr')[1].querySelector('.tag') as HTMLElement).click();
    expect(navigate).toHaveBeenCalledWith(['/scans', id(1)]);

    navigate.mockClear();
    navigate.mockResolvedValue(true);
    (el.querySelector('tbody tr a') as HTMLElement).click();
    expect(navigate).not.toHaveBeenCalled(); // the link navigates itself
  });

  describe('Compare', () => {
    it(`is disabled with "${NEED_TWO_SCANS}" for a single scan`, async () => {
      await open();
      answer(ok([succeeded(1)]));
      expect(compare()?.getAttribute('aria-disabled')).toBe('true');
      expect(compare()?.title).toBe(NEED_TWO_SCANS);
      expect(text('.hint')).toBe(NEED_TWO_SCANS);
    });

    it('counts only succeeded scans', async () => {
      await open();
      answer(ok([job({ id: id(2), status: 'failed' }), succeeded(1)]));
      expect(compare()?.title).toBe(NEED_TWO_SCANS);
    });

    it('stays disabled until story 015 with two or more succeeded scans', async () => {
      await open();
      answer(ok([succeeded(2), succeeded(1)]));
      expect(compare()?.getAttribute('aria-disabled')).toBe('true');
      expect(compare()?.title).toBe(COMPARE_SOON);
    });
  });

  it('shows the empty state for a repository with no scans', async () => {
    await open('/scans/history?repo=redis');
    answer({ kind: 'ok', repository: 'redis', scans: [] });
    expect(text('.empty h2')).toBe('No scans of redis yet.');
    expect(compare()).toBeNull();
  });

  it('shows the invalid state without a request when repo is missing', async () => {
    await open('/scans/history');
    expect(history).not.toHaveBeenCalled();
    expect(text('.empty h2')).toBe('No image repository to show.');
    expect(text('h1')).toBe('Scan history');
    expect(text('.crumbs')).toBe('Scans›History');
  });

  it('shows the invalid state when the API rejects the repository', async () => {
    await open('/scans/history?repo=nginx%3A1.27');
    answer({ kind: 'invalid' });
    expect(text('.empty h2')).toBe('No image repository to show.');
  });

  it('shows the error banner and retries', async () => {
    await open();
    answer({ kind: 'failed', reason: 'unreachable' });
    expect(text('app-banner')).toContain('Couldn’t load the scan history.');
    expect(text('app-banner')).toContain('docker compose ps');
    (el.querySelector('.retry') as HTMLElement).click();
    harness.detectChanges();
    expect(history).toHaveBeenCalledTimes(2);
    answer({ kind: 'failed', reason: 'server' });
    expect(text('app-banner')).toContain('docker compose logs dctri');
  });

  it('polls while a scan is active, keeps rows on a failed poll, and stops when none are', async () => {
    vi.useFakeTimers();
    await open();
    answer(ok([job({ id: id(2), status: 'running' }), succeeded(1)]));
    vi.advanceTimersByTime(SCAN_POLL_MS);
    expect(history).toHaveBeenCalledTimes(2);
    answer({ kind: 'failed', reason: 'unreachable' });
    expect(rows()).toHaveLength(2);
    vi.advanceTimersByTime(SCAN_POLL_MS);
    expect(history).toHaveBeenCalledTimes(3);
    answer(ok([succeeded(2), succeeded(1)]));
    vi.advanceTimersByTime(SCAN_POLL_MS * 3);
    expect(history).toHaveBeenCalledTimes(3);
  });
});
