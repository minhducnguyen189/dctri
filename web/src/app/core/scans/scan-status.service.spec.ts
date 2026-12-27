import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { DOCUMENT } from '@angular/common';
import { TestBed } from '@angular/core/testing';

import { AuthService } from '../auth/auth.service';
import { ScanStatusService } from './scan-status.service';
import { hexId, job } from './scans.fixtures';
import { SCAN_POLL_MS, SCANS_LATEST_URL, SCANS_URL } from './scans.model';

describe('ScanStatusService', () => {
  let svc: ScanStatusService;
  let http: HttpTestingController;
  let doc: Document;
  let hidden = false;

  beforeEach(() => {
    vi.useFakeTimers();
    hidden = false;
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    doc = TestBed.inject(DOCUMENT);
    vi.spyOn(doc, 'visibilityState', 'get').mockImplementation(() =>
      hidden ? 'hidden' : 'visible',
    );
    svc = TestBed.inject(ScanStatusService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    http.verify();
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  function loadWith(...scans: ReturnType<typeof job>[]) {
    svc.load();
    http.expectOne(SCANS_LATEST_URL).flush({ scans, succeeded: [] });
    TestBed.tick();
  }

  function tick() {
    vi.advanceTimersByTime(SCAN_POLL_MS);
  }

  it('keys the latest jobs by image id', () => {
    const a = job({ status: 'succeeded' });
    const b = job({ id: 'x', imageId: hexId('b'), status: 'failed', error: 'boom' });
    loadWith(a, b);
    expect(svc.latest().get(hexId('a'))).toEqual(a);
    expect(svc.latest().get(hexId('b'))).toEqual(b);
    expect(svc.anyActive()).toBe(false);
  });

  it('does not poll while nothing is active', () => {
    loadWith(job({ status: 'succeeded' }));
    tick();
    tick();
    http.expectNone(SCANS_LATEST_URL);
  });

  it('polls every 2 s while a job is active and stops once all have finished', () => {
    loadWith(job({ status: 'queued' }));
    vi.advanceTimersByTime(SCAN_POLL_MS - 1);
    http.expectNone(SCANS_LATEST_URL);
    vi.advanceTimersByTime(1);
    http.expectOne(SCANS_LATEST_URL).flush({ scans: [job({ status: 'running' })], succeeded: [] });
    TestBed.tick();
    tick();
    http
      .expectOne(SCANS_LATEST_URL)
      .flush({ scans: [job({ status: 'succeeded' })], succeeded: [] });
    TestBed.tick();
    tick();
    http.expectNone(SCANS_LATEST_URL);
  });

  it('pauses while the tab is hidden and fetches at once when it is shown', () => {
    loadWith(job({ status: 'running' }));
    hidden = true;
    doc.dispatchEvent(new Event('visibilitychange'));
    TestBed.tick();
    tick();
    tick();
    http.expectNone(SCANS_LATEST_URL);
    hidden = false;
    doc.dispatchEvent(new Event('visibilitychange'));
    http.expectOne(SCANS_LATEST_URL).flush({ scans: [job({ status: 'running' })], succeeded: [] });
    TestBed.tick();
    tick();
    http.expectOne(SCANS_LATEST_URL).flush({ scans: [], succeeded: [] });
  });

  it('scan() merges the returned jobs at once and starts polling', () => {
    loadWith(job({ status: 'succeeded' }));
    let result: unknown;
    svc.scan([hexId('a')]).subscribe((r) => (result = r));
    const queued = job({ id: 'new', status: 'queued' });
    http.expectOne(SCANS_URL).flush({ jobs: [{ ...queued, created: true }], missing: [] });
    TestBed.tick();
    expect(result).toEqual({ kind: 'ok', jobs: [{ ...queued, created: true }], missing: [] });
    expect(svc.latest().get(hexId('a'))).toEqual(queued);
    expect(svc.anyActive()).toBe(true);
    tick();
    http.expectOne(SCANS_LATEST_URL).flush({ scans: [], succeeded: [] });
  });

  it('keys the newest succeeded jobs by image id, and scan() leaves them alone', () => {
    const ok = job({
      status: 'succeeded',
      counts: { critical: 1, high: 0, medium: 0, low: 0, unknown: 0 },
    });
    const rescan = job({ id: 'new', status: 'queued' });
    svc.load();
    http.expectOne(SCANS_LATEST_URL).flush({ scans: [rescan], succeeded: [ok] });
    TestBed.tick();
    expect(svc.latest().get(hexId('a'))).toEqual(rescan);
    expect(svc.succeeded().get(hexId('a'))).toEqual(ok);
    svc.scan([hexId('b')]).subscribe();
    const queuedB = job({ id: 'b1', imageId: hexId('b'), status: 'queued' });
    http.expectOne(SCANS_URL).flush({ jobs: [{ ...queuedB, created: true }], missing: [] });
    expect(svc.succeeded().get(hexId('a'))).toEqual(ok);
    expect(svc.succeeded().has(hexId('b'))).toBe(false);
    tick();
    http.expectOne(SCANS_LATEST_URL).flush({ scans: [], succeeded: [] });
  });

  it('a failed poll keeps the last map', () => {
    loadWith(job({ status: 'running' }));
    tick();
    http.expectOne(SCANS_LATEST_URL).flush({ error: 'internal' }, { status: 500, statusText: 'x' });
    expect(svc.latest().get(hexId('a'))?.status).toBe('running');
    tick();
    http.expectOne(SCANS_LATEST_URL).flush({ scans: [], succeeded: [] });
  });

  it('skips a load while one is in flight', () => {
    svc.load();
    svc.load();
    http.expectOne(SCANS_LATEST_URL).flush({ scans: [], succeeded: [] });
  });

  it('stops polling once the user is signed out', () => {
    loadWith(job({ status: 'running' }));
    TestBed.inject(AuthService).signedOut();
    TestBed.tick();
    tick();
    http.expectNone(SCANS_LATEST_URL);
  });

  it('a load from before the scan was queued does not hide the new job', () => {
    svc.load();
    const early = http.expectOne(SCANS_LATEST_URL);
    svc.scan([hexId('a')]).subscribe();
    const queued = job({ id: 'new', status: 'queued' });
    http.expectOne(SCANS_URL).flush({ jobs: [{ ...queued, created: true }], missing: [] });
    if (!early.cancelled) early.flush({ scans: [], succeeded: [] });
    expect(svc.latest().get(hexId('a'))).toEqual(queued);
    http.expectOne(SCANS_LATEST_URL).flush({ scans: [queued], succeeded: [] });
    expect(svc.anyActive()).toBe(true);
  });
});
