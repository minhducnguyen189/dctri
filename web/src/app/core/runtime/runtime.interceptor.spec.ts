import { HttpClient, provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { RuntimeStatusService } from './runtime-status.service';
import { runtimeInterceptor } from './runtime.interceptor';

describe('runtimeInterceptor', () => {
  let http: HttpClient;
  let ctrl: HttpTestingController;
  let markDown: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    markDown = vi.fn();
    TestBed.configureTestingModule({
      providers: [
        provideHttpClient(withInterceptors([runtimeInterceptor])),
        provideHttpClientTesting(),
        { provide: RuntimeStatusService, useValue: { markDown } },
      ],
    });
    http = TestBed.inject(HttpClient);
    ctrl = TestBed.inject(HttpTestingController);
  });

  afterEach(() => ctrl.verify());

  async function fail(url: string, status: number, body: object) {
    const p = firstValueFrom(http.get(url)).catch((e: unknown) => e);
    ctrl.expectOne(url).flush(body, { status, statusText: 'x' });
    return p;
  }

  it('a 503 runtime_unavailable marks the runtime down and still reaches the caller', async () => {
    const err = await fail('/api/images', 503, { error: 'runtime_unavailable' });
    expect(err).toBeTruthy();
    expect(markDown).toHaveBeenCalledTimes(1);
  });

  it('ignores a 503 with another body', async () => {
    await fail('/api/images', 503, { error: 'other' });
    expect(markDown).not.toHaveBeenCalled();
  });

  it('ignores other statuses', async () => {
    await fail('/api/images', 500, { error: 'runtime_unavailable' });
    expect(markDown).not.toHaveBeenCalled();
  });

  it('ignores non-API URLs', async () => {
    await fail('/assets/x.json', 503, { error: 'runtime_unavailable' });
    expect(markDown).not.toHaveBeenCalled();
  });
});
