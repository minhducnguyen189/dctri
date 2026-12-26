import { provideHttpClient, withInterceptors, withXhr } from '@angular/common/http';
import { ApplicationConfig, provideBrowserGlobalErrorListeners } from '@angular/core';
import { provideRouter } from '@angular/router';

import { authInterceptor } from './core/auth/auth.interceptor';
import { runtimeInterceptor } from './core/runtime/runtime.interceptor';
import { routes } from './app.routes';

// XHR, because fetch reports no upload progress (restoring a backup).
export const appConfig: ApplicationConfig = {
  providers: [provideBrowserGlobalErrorListeners(), provideRouter(routes), provideHttpClient(withXhr(), withInterceptors([authInterceptor, runtimeInterceptor]))],
};
