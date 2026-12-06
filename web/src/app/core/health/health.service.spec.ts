import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { HEALTH_URL, HealthService } from './health.service';

describe('HealthService', () => {
  let service: HealthService;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting()] });
    service = TestBed.inject(HealthService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  const ok = { status: 'ok', version: '1', db: 'ok', runtime: 'docker', runtimeVersion: '27.3.1' };

  it('maps 200 + runtime available to ok', async () => {
    const p = firstValueFrom(service.check());
    http.expectOne(HEALTH_URL).flush(ok);
    expect((await p).kind).toBe('ok');
  });

  it('maps 200 + runtime unavailable to runtime-unavailable', async () => {
    const p = firstValueFrom(service.check());
    http.expectOne(HEALTH_URL).flush({ ...ok, runtime: 'unavailable', runtimeVersion: '' });
    expect((await p).kind).toBe('runtime-unavailable');
  });

  it('maps 503 with a health body to db-error', async () => {
    const p = firstValueFrom(service.check());
    http.expectOne(HEALTH_URL).flush({ ...ok, status: 'error', db: 'error' }, { status: 503, statusText: 'x' });
    expect((await p).kind).toBe('db-error');
  });

  it('maps 503 without a health body (e.g. a proxy page) to server-unreachable', async () => {
    const p = firstValueFrom(service.check());
    http.expectOne(HEALTH_URL).flush('<html>bad gateway</html>', { status: 503, statusText: 'x' });
    expect((await p).kind).toBe('server-unreachable');
  });

  it('maps a non-health 200 body (e.g. index.html) to server-unreachable', async () => {
    const p = firstValueFrom(service.check());
    http.expectOne(HEALTH_URL).flush({ hello: 'world' });
    expect((await p).kind).toBe('server-unreachable');
  });

  it('maps a network error to server-unreachable', async () => {
    const p = firstValueFrom(service.check());
    http.expectOne(HEALTH_URL).error(new ProgressEvent('error'));
    expect((await p).kind).toBe('server-unreachable');
  });
});
