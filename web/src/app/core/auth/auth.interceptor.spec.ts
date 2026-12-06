import { HttpClient, provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { firstValueFrom } from 'rxjs';

import { authInterceptor } from './auth.interceptor';
import { AuthService } from './auth.service';

describe('authInterceptor', () => {
  let http: HttpClient;
  let ctrl: HttpTestingController;
  let navigate: ReturnType<typeof vi.spyOn>;
  let auth: AuthService;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        provideHttpClient(withInterceptors([authInterceptor])),
        provideHttpClientTesting(),
      ],
    });
    http = TestBed.inject(HttpClient);
    ctrl = TestBed.inject(HttpTestingController);
    auth = TestBed.inject(AuthService);
    auth.user.set({ id: 1, username: 'admin', isAdmin: true });
    navigate = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
  });

  afterEach(() => ctrl.verify());

  async function fail(url: string, status: number) {
    const p = firstValueFrom(http.get(url)).catch((e: unknown) => e);
    ctrl.expectOne(url).flush({ error: 'x' }, { status, statusText: 'x' });
    return p;
  }

  it('a 401 from an API call signs out and goes to /login?reason=expired', async () => {
    const err = await fail('/api/images', 401);
    expect(err).toBeTruthy(); // rethrown to the caller
    expect(auth.user()).toBeNull();
    expect(navigate).toHaveBeenCalledWith(['/login'], {
      queryParams: { reason: 'expired', returnUrl: '/' },
    });
  });

  it.each(['/api/login', '/api/session', '/api/logout'])(
    'leaves a 401 from %s to its caller',
    async (url) => {
      await fail(url, 401);
      expect(auth.user()).not.toBeNull();
      expect(navigate).not.toHaveBeenCalled();
    },
  );

  it('ignores other statuses', async () => {
    await fail('/api/images', 500);
    expect(auth.user()).not.toBeNull();
    expect(navigate).not.toHaveBeenCalled();
  });
});
