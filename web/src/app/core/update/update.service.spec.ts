import { DOCUMENT } from '@angular/common';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';

import { updateInfo, updateRun } from './update.fixtures';
import {
  UPDATE_CHECK_URL,
  UPDATE_LOST_MS,
  UPDATE_POLL_MS,
  UPDATE_RECHECK_MS,
  UPDATE_REFRESH_MS,
  UPDATE_URL,
} from './update.model';
import { UpdateService } from './update.service';

describe('UpdateService', () => {
  let http: HttpTestingController;
  let service: UpdateService;
  let reload: ReturnType<typeof vi.fn>;
  let stored: Map<string, string>;

  beforeEach(() => {
    vi.useFakeTimers();
    reload = vi.fn();
    stored = new Map();
    const sessionStorage = {
      getItem: (k: string) => stored.get(k) ?? null,
      setItem: (k: string, v: string) => stored.set(k, v),
      removeItem: (k: string) => stored.delete(k),
    };
    TestBed.configureTestingModule({
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        {
          provide: DOCUMENT,
          useValue: { defaultView: { location: { reload }, sessionStorage } },
        },
      ],
    });
    http = TestBed.inject(HttpTestingController);
    service = TestBed.inject(UpdateService);
  });

  afterEach(() => {
    http.verify();
    vi.useRealTimers();
  });

  const answer = (body: object, status = 200) =>
    http.expectOne(UPDATE_URL).flush(body, { status, statusText: 'x' });

  function startUpdate() {
    let result: unknown = 'pending';
    service.start().subscribe((r) => (result = r));
    const r = http.expectOne(UPDATE_URL);
    expect(r.request.method).toBe('POST');
    r.flush(updateInfo({ update: updateRun() }), { status: 202, statusText: 'x' });
    expect(result).toBeNull();
  }

  it('asks now and every hour while watched', () => {
    const sub = service.watch().subscribe();
    vi.advanceTimersByTime(0);
    answer(updateInfo());
    expect(service.info()?.latest).toBe('1.2.0');
    vi.advanceTimersByTime(UPDATE_RECHECK_MS);
    answer(updateInfo());
    vi.advanceTimersByTime(UPDATE_REFRESH_MS - UPDATE_RECHECK_MS);
    answer(updateInfo({ latest: null }));
    expect(service.info()?.latest).toBeNull();
    sub.unsubscribe();
    vi.advanceTimersByTime(UPDATE_REFRESH_MS);
  });

  it('asks again soon after opening: dctri may still be checking after its start', () => {
    const sub = service.watch().subscribe();
    vi.advanceTimersByTime(0);
    answer(updateInfo({ latest: null }));
    vi.advanceTimersByTime(UPDATE_RECHECK_MS);
    answer(updateInfo());
    expect(service.info()?.latest).toBe('1.2.0');
    sub.unsubscribe();
  });

  it('follows an update through 503 and lost connections, then reloads on the new version', () => {
    startUpdate();
    vi.advanceTimersByTime(UPDATE_POLL_MS);
    answer({ error: 'updating' }, 503);
    expect(service.silent()).toBe(true);
    vi.advanceTimersByTime(UPDATE_POLL_MS);
    http.expectOne(UPDATE_URL).error(new ProgressEvent('error'));
    expect(service.running()).toBe(true);
    vi.advanceTimersByTime(UPDATE_POLL_MS);
    answer(updateInfo({ current: '1.2.0', update: updateRun({ step: 'waiting' }) }));
    expect(service.silent()).toBe(false);
    expect(reload).not.toHaveBeenCalled(); // the helper may still roll back
    vi.advanceTimersByTime(UPDATE_POLL_MS);
    answer(updateInfo({ latest: null, update: updateRun({ status: 'succeeded' }) }));
    expect(reload).toHaveBeenCalledOnce();
    expect(service.takeUpdated()).toBe('1.2.0');
    expect(service.takeUpdated()).toBeNull();
    vi.advanceTimersByTime(UPDATE_POLL_MS * 5);
  });

  it('stops following after a rollback, without a reload', () => {
    startUpdate();
    vi.advanceTimersByTime(UPDATE_POLL_MS);
    answer(updateInfo({ update: updateRun({ status: 'rolled_back', error: 'boom' }) }));
    vi.advanceTimersByTime(UPDATE_POLL_MS * 5);
    expect(service.running()).toBe(false);
    expect(reload).not.toHaveBeenCalled();
  });

  it('doesn’t reload a tab that only watched someone else’s update', () => {
    const sub = service.watch().subscribe();
    vi.advanceTimersByTime(0);
    answer(updateInfo({ update: updateRun() }));
    vi.advanceTimersByTime(UPDATE_POLL_MS);
    answer(updateInfo({ latest: null, update: updateRun({ status: 'succeeded' }) }));
    expect(reload).not.toHaveBeenCalled();
    sub.unsubscribe();
  });

  it('gives up hope after 10 silent minutes, but keeps asking', () => {
    startUpdate();
    for (let t = 0; t < UPDATE_LOST_MS; t += UPDATE_POLL_MS) {
      expect(service.lost()).toBe(false);
      vi.advanceTimersByTime(UPDATE_POLL_MS);
      http.expectOne(UPDATE_URL).error(new ProgressEvent('error'));
    }
    expect(service.lost()).toBe(true);
    vi.advanceTimersByTime(UPDATE_POLL_MS);
    answer(updateInfo({ update: updateRun({ status: 'rolled_back' }) }));
    expect(service.lost()).toBe(false);
  });

  it.each([
    [409, { error: 'scan_running' }, { kind: 'busy', what: 'scan' }],
    [409, { error: 'upgrade_running' }, { kind: 'busy', what: 'upgrade' }],
    [409, { error: 'cannot_update', reason: 'pinned' }, { kind: 'cannot', reason: 'pinned' }],
    [409, { error: 'no_update' }, { kind: 'no-update' }],
    [500, { error: 'internal' }, { kind: 'server' }],
  ])('start: %i %o', (status, body, want) => {
    let got: unknown;
    service.start().subscribe((r) => (got = r));
    answer(body, status);
    expect(got).toEqual(want);
  });

  it('check shows what dctri found', () => {
    let got: unknown = 'pending';
    service.check().subscribe((r) => (got = r));
    const r = http.expectOne(UPDATE_CHECK_URL);
    expect(r.request.method).toBe('POST');
    r.flush(updateInfo({ latest: '1.3.0' }));
    expect(got).toBeNull();
    expect(service.info()?.latest).toBe('1.3.0');
  });

  it.each([
    [502, { error: 'check_failed' }, 'registry'],
    [500, { error: 'internal' }, 'server'],
    [200, {}, 'server'],
  ])('check: %i %o is %s', (status, body, want) => {
    let got: unknown;
    service.check().subscribe((r) => (got = r));
    http.expectOne(UPDATE_CHECK_URL).flush(body, { status, statusText: 'x' });
    expect(got).toBe(want);
    expect(service.info()).toBeNull();
  });

  it('check: no answer is unreachable', () => {
    let got: unknown;
    service.check().subscribe((r) => (got = r));
    http.expectOne(UPDATE_CHECK_URL).error(new ProgressEvent('error'));
    expect(got).toBe('unreachable');
  });

  it('start joins an update that already runs', () => {
    let got: unknown = 'pending';
    service.start().subscribe((r) => (got = r));
    answer({ error: 'update_running' }, 409);
    answer(updateInfo({ update: updateRun({ status: 'failed' }) }));
    expect(got).toBeNull();
  });
});
