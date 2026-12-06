import { provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';

import { AuthService } from '../auth/auth.service';
import { RuntimeStatusService } from './runtime-status.service';
import { runtimeInterceptor } from './runtime.interceptor';
import { RUNTIME_RETRY_MS, RUNTIME_URL } from './runtime.model';

const DOWN = { error: 'runtime_unavailable' };
const DOWN_STATUS = { status: 503, statusText: 'Service Unavailable' };

describe('RuntimeStatusService', () => {
  let svc: RuntimeStatusService;
  let ctrl: HttpTestingController;
  let auth: AuthService;

  beforeEach(() => {
    vi.useFakeTimers();
    TestBed.configureTestingModule({
      providers: [
        provideHttpClient(withInterceptors([runtimeInterceptor])),
        provideHttpClientTesting(),
      ],
    });
    svc = TestBed.inject(RuntimeStatusService);
    ctrl = TestBed.inject(HttpTestingController);
    auth = TestBed.inject(AuthService);
    auth.user.set({
      id: '0190a000-0000-7000-8000-000000000001',
      username: 'admin',
      isAdmin: true,
      mustChangePassword: false,
    });
  });

  afterEach(() => {
    ctrl.verify();
    vi.useRealTimers();
  });

  it('starts unknown', () => {
    expect(svc.state()).toEqual({ kind: 'unknown' });
  });

  it('check() with a 200 is up', () => {
    svc.check();
    ctrl.expectOne(RUNTIME_URL).flush({ runtime: 'docker', version: '27.3.1' });
    expect(svc.state()).toEqual({ kind: 'up', info: { runtime: 'docker', version: '27.3.1' } });
  });

  it('check() with 503 runtime_unavailable is down and polls until the runtime is back', () => {
    svc.check();
    ctrl.expectOne(RUNTIME_URL).flush(DOWN, DOWN_STATUS);
    expect(svc.state()).toEqual({ kind: 'down' });

    vi.advanceTimersByTime(RUNTIME_RETRY_MS - 1);
    ctrl.expectNone(RUNTIME_URL);
    vi.advanceTimersByTime(1);
    ctrl.expectOne(RUNTIME_URL).flush(DOWN, DOWN_STATUS);
    expect(svc.state()).toEqual({ kind: 'down' });

    vi.advanceTimersByTime(RUNTIME_RETRY_MS);
    ctrl.expectOne(RUNTIME_URL).flush({ runtime: 'podman', version: '5.2.0' });
    expect(svc.state()).toEqual({ kind: 'up', info: { runtime: 'podman', version: '5.2.0' } });

    vi.advanceTimersByTime(RUNTIME_RETRY_MS * 3);
    ctrl.expectNone(RUNTIME_URL); // no polling while up
  });

  it('check() skips while a check is already in flight', () => {
    svc.check();
    svc.check();
    ctrl.expectOne(RUNTIME_URL).flush({ runtime: 'docker', version: '27.3.1' });
    svc.check();
    ctrl.expectOne(RUNTIME_URL).flush({ runtime: 'docker', version: '27.3.1' });
  });

  it('markDown() twice runs a single poll loop', () => {
    svc.markDown();
    svc.markDown();
    vi.advanceTimersByTime(RUNTIME_RETRY_MS);
    expect(ctrl.match(RUNTIME_URL).length).toBe(1);
  });

  it('does not overlap polls while a request is pending', () => {
    svc.markDown();
    vi.advanceTimersByTime(RUNTIME_RETRY_MS * 3);
    const reqs = ctrl.match(RUNTIME_URL);
    expect(reqs.length).toBe(1);
    reqs[0].flush({ runtime: 'docker', version: '27.3.1' });
  });

  it('a network error or other 5xx leaves the state unchanged and keeps polling', () => {
    svc.check();
    ctrl.expectOne(RUNTIME_URL).flush({ runtime: 'docker', version: '27.3.1' });
    svc.check();
    ctrl.expectOne(RUNTIME_URL).error(new ProgressEvent('error'), { status: 0 });
    expect(svc.state().kind).toBe('up');

    svc.markDown();
    vi.advanceTimersByTime(RUNTIME_RETRY_MS);
    ctrl.expectOne(RUNTIME_URL).flush({ error: 'internal' }, { status: 500, statusText: 'x' });
    expect(svc.state().kind).toBe('down');
    vi.advanceTimersByTime(RUNTIME_RETRY_MS);
    ctrl.expectOne(RUNTIME_URL).flush({ runtime: 'docker', version: '27.3.1' });
    expect(svc.state().kind).toBe('up');
  });

  it('stops polling once the user is signed out', () => {
    svc.markDown();
    auth.signedOut();
    vi.advanceTimersByTime(RUNTIME_RETRY_MS * 2);
    ctrl.expectNone(RUNTIME_URL);
  });

  it('can be marked down again after recovering', () => {
    svc.markDown();
    vi.advanceTimersByTime(RUNTIME_RETRY_MS);
    ctrl.expectOne(RUNTIME_URL).flush({ runtime: 'docker', version: '27.3.1' });
    svc.markDown();
    expect(svc.state().kind).toBe('down');
    vi.advanceTimersByTime(RUNTIME_RETRY_MS);
    ctrl.expectOne(RUNTIME_URL).flush({ runtime: 'docker', version: '27.3.1' });
    expect(svc.state().kind).toBe('up');
  });
});
