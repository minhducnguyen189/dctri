import { HttpEventType, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { ApplyResult, UploadEvent } from './restore.model';
import { RESTORE_URL, RestoreService } from './restore.service';

describe('RestoreService', () => {
  let service: RestoreService;
  let http: HttpTestingController;
  const file = new Blob(['archive'], { type: 'application/x-gzip' });

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(RestoreService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  function upload(): UploadEvent[] {
    const events: UploadEvent[] = [];
    service.upload('settings', file).subscribe((e) => events.push(e));
    return events;
  }

  it.each([
    ['settings', '/api/restore'],
    ['setup', '/api/setup/restore'],
  ] as const)('%s uses %s', async (source, url) => {
    expect(RESTORE_URL[source]).toBe(url);
    service.upload(source, file).subscribe();
    const up = http.expectOne({ method: 'POST', url });
    expect(up.request.body).toBe(file);
    expect(up.request.headers.get('Content-Type')).toBe('application/gzip');
    up.flush({ id: 'x', appVersion: '1', createdAt: '' });

    const applied = firstValueFrom(service.apply(source, 'x'));
    http
      .expectOne({ method: 'POST', url: `${url}/x` })
      .flush(null, { status: 204, statusText: 'No Content' });
    expect(await applied).toEqual({ kind: 'restored' });
  });

  it('reports progress, then the checked backup', () => {
    const events = upload();
    const req = http.expectOne('/api/restore');
    req.event({ type: HttpEventType.UploadProgress, loaded: 1, total: 3 });
    req.event({ type: HttpEventType.UploadProgress, loaded: 3, total: 3 });
    const backup = { id: 'x', appVersion: '1.0.0', createdAt: '2026-12-08T10:15:00.000Z' };
    req.flush(backup);
    expect(events).toEqual([
      { kind: 'progress', percent: 33 },
      { kind: 'progress', percent: 100 },
      { kind: 'ready', ...backup },
    ]);
  });

  it('drops a creation time that is no date', () => {
    const events = upload();
    http.expectOne('/api/restore').flush({ id: 'x', appVersion: '1.0.0', createdAt: 'soon' });
    expect(events).toEqual([{ kind: 'ready', id: 'x', appVersion: '1.0.0', createdAt: '' }]);
  });

  it.each<[number, object | string, UploadEvent]>([
    [422, { error: 'not_a_backup' }, { kind: 'rejected', reason: 'not-a-backup' }],
    [422, { error: 'corrupted' }, { kind: 'rejected', reason: 'corrupted' }],
    [
      422,
      { error: 'newer_version', appVersion: '1.3.0', currentVersion: '1.1.0' },
      { kind: 'rejected', reason: 'newer', appVersion: '1.3.0', currentVersion: '1.1.0' },
    ],
    [409, { error: 'already_set_up' }, { kind: 'already-set-up' }],
    [507, { error: 'disk_full' }, { kind: 'failed', reason: 'disk-full' }],
    [503, { error: 'restoring' }, { kind: 'failed', reason: 'busy' }],
    [500, { error: 'internal' }, { kind: 'failed', reason: 'server' }],
    [413, '<html>too large</html>', { kind: 'failed', reason: 'unreachable' }],
    [502, '<html>bad gateway</html>', { kind: 'failed', reason: 'unreachable' }],
  ])('upload: HTTP %i %o', (status, body, want) => {
    const events = upload();
    http.expectOne('/api/restore').flush(body, { status, statusText: 'x' });
    expect(events).toEqual([want]);
  });

  it('a dropped upload is unreachable', () => {
    const events = upload();
    http.expectOne('/api/restore').error(new ProgressEvent('error'));
    expect(events).toEqual([{ kind: 'failed', reason: 'unreachable' }]);
  });

  it.each<[number, object | string, ApplyResult]>([
    [404, { error: 'restore_not_found' }, { kind: 'failed', reason: 'expired' }],
    [409, { error: 'upgrade_running' }, { kind: 'failed', reason: 'upgrade-running' }],
    [409, { error: 'already_set_up' }, { kind: 'already-set-up' }],
    [500, { error: 'restore_failed' }, { kind: 'failed', reason: 'not-restored' }],
    [503, { error: 'restoring' }, { kind: 'failed', reason: 'busy' }],
    [502, 'bad gateway', { kind: 'lost' }],
    [503, 'unavailable', { kind: 'lost' }],
    [504, 'timeout', { kind: 'lost' }],
  ])('apply: HTTP %i %o', async (status, body, want) => {
    const result = firstValueFrom(service.apply('settings', 'x'));
    http.expectOne('/api/restore/x').flush(body, { status, statusText: 'x' });
    expect(await result).toEqual(want);
  });

  it('a connection dropped while restoring is lost, not failed', async () => {
    const result = firstValueFrom(service.apply('settings', 'x'));
    http.expectOne('/api/restore/x').error(new ProgressEvent('error'));
    expect(await result).toEqual({ kind: 'lost' });
  });
});
