import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { BACKUP_URL, BackupService } from './backup.service';

describe('BackupService', () => {
  let service: BackupService;
  let http: HttpTestingController;
  const archive = new Blob(['archive']);
  const headers = {
    'Content-Type': 'application/gzip',
    'Content-Disposition': 'attachment; filename="dctri-backup-20261225-143005.tar.gz"',
  };

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(BackupService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  it('returns the file under the name the server gave it', async () => {
    const result = firstValueFrom(service.download());
    const req = http.expectOne({ method: 'POST', url: BACKUP_URL });
    expect(req.request.responseType).toBe('blob');
    req.flush(archive, { headers });
    expect(await result).toEqual({
      kind: 'ok',
      filename: 'dctri-backup-20261225-143005.tar.gz',
      file: archive,
    });
  });

  it.each([
    ['HTML instead of an archive', { ...headers, 'Content-Type': 'text/html' }],
    ['no filename', { 'Content-Type': 'application/gzip' }],
    [
      'an unexpected filename',
      { ...headers, 'Content-Disposition': 'attachment; filename="../evil.sh"' },
    ],
  ])('a 200 with %s is unreachable', async (_, h: Record<string, string>) => {
    const result = firstValueFrom(service.download());
    http.expectOne(BACKUP_URL).flush(archive, { headers: h });
    expect(await result).toEqual({ kind: 'failed', reason: 'unreachable' });
  });

  it.each([
    [507, 'disk-full'],
    [500, 'server'],
    [403, 'server'],
    [502, 'unreachable'],
    [503, 'unreachable'],
    [504, 'unreachable'],
  ])('HTTP %i is %s', async (status, reason) => {
    const result = firstValueFrom(service.download());
    http.expectOne(BACKUP_URL).flush(new Blob(['{}']), { status, statusText: 'x' });
    expect(await result).toEqual({ kind: 'failed', reason });
  });

  it('a dropped connection is unreachable', async () => {
    const result = firstValueFrom(service.download());
    http.expectOne(BACKUP_URL).error(new ProgressEvent('error'));
    expect(await result).toEqual({ kind: 'failed', reason: 'unreachable' });
  });
});
