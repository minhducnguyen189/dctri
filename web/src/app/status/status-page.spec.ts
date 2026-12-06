import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';

import { Health } from '../core/health/health.model';
import { HEALTH_URL } from '../core/health/health.service';
import { SETUP_DOCS_URL } from '../core/runtime/runtime.model';
import { SKELETON_DELAY_MS, StatusPage } from './status-page';

const health = (over: Partial<Health> = {}): Health => ({
  status: 'ok',
  version: '0.1.0',
  db: 'ok',
  runtime: 'docker',
  runtimeVersion: '27.3.1',
  ...over,
});

describe('StatusPage', () => {
  let fixture: ComponentFixture<StatusPage>;
  let http: HttpTestingController;
  let el: HTMLElement;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [StatusPage],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    }).compileComponents();
    fixture = TestBed.createComponent(StatusPage);
    http = TestBed.inject(HttpTestingController);
    el = fixture.nativeElement as HTMLElement;
    fixture.detectChanges();
  });

  afterEach(() => http.verify());

  const text = () => el.textContent?.replace(/\s+/g, ' ') ?? '';
  const chips = () => Array.from(el.querySelectorAll('app-status-chip')).map((c) => c.textContent?.trim());
  const button = () => el.querySelector<HTMLButtonElement>('button');

  async function respond(body: object, status = 200, statusText = 'OK') {
    http.expectOne(HEALTH_URL).flush(body, { status, statusText });
    await fixture.whenStable();
    fixture.detectChanges();
  }

  it('shows skeleton while loading', async () => {
    expect(el.querySelector('h1')?.textContent).toContain('Checking status…');
    expect(el.querySelector('section.card')?.getAttribute('aria-busy')).toBe('true');
    const skels = el.querySelectorAll('.skel');
    expect(skels.length).toBe(3);
    expect(skels[0].classList.contains('shown')).toBe(false); // no flash for fast responses

    await new Promise((r) => setTimeout(r, SKELETON_DELAY_MS + 20));
    fixture.detectChanges();
    expect(el.querySelector('.skel')?.classList.contains('shown')).toBe(true);
    expect(text()).toContain('Version —');

    await respond(health());
  });

  it('shows ok state with the engine and version when the runtime is connected', async () => {
    await respond(health());
    expect(el.querySelector('h1')?.textContent).toContain('dctri is running');
    expect(text()).toContain('Everything is connected.');
    expect(chips()).toEqual(['OK', 'OK', 'Docker 27.3.1']);
    expect(text()).toContain('Version 0.1.0');
    expect(el.querySelector('app-banner')).toBeNull();
    expect(button()).toBeNull();
    expect(el.querySelector('section.card')?.hasAttribute('aria-busy')).toBe(false);
  });

  it('names Podman and its version in the runtime row', async () => {
    await respond(health({ runtime: 'podman', runtimeVersion: '5.2.0' }));
    expect(chips()).toEqual(['OK', 'OK', 'Podman 5.2.0']);
  });

  it('shows runtime-unavailable banner and Check again', async () => {
    await respond(health({ runtime: 'unavailable', runtimeVersion: '' }));
    expect(text()).toContain('The container runtime isn’t connected yet.');
    expect(chips()).toEqual(['OK', 'OK', 'Not reachable']);
    expect(el.querySelector('app-banner')?.textContent).toContain('Container runtime not reachable.');
    expect(el.querySelector<HTMLAnchorElement>('app-banner a')?.href).toBe(SETUP_DOCS_URL);
    expect(button()?.textContent?.trim()).toBe('Check again');
  });

  it('maps 503 with body to db-error', async () => {
    await respond(health({ status: 'error', db: 'error' }), 503, 'Service Unavailable');
    expect(el.querySelector('h1')?.textContent).toContain('Database problem');
    expect(chips()).toEqual(['OK', 'Error', 'Docker 27.3.1']);
    expect(el.querySelector('app-banner.err')?.textContent).toContain('docker compose logs dctri');
    expect(button()?.textContent?.trim()).toBe('Retry');
  });

  it('maps network error to server-unreachable', async () => {
    http.expectOne(HEALTH_URL).error(new ProgressEvent('error'));
    await fixture.whenStable();
    fixture.detectChanges();
    expect(el.querySelector('h1')?.textContent).toContain('Can’t reach the dctri server');
    expect(chips()).toEqual(['Unreachable', 'Unknown', 'Unknown']);
    expect(text()).toContain('docker compose ps');
    expect(text()).toContain('Version —');
    expect(button()?.textContent?.trim()).toBe('Retry');
  });

  it('Retry refetches health', async () => {
    http.expectOne(HEALTH_URL).error(new ProgressEvent('error'));
    await fixture.whenStable();
    fixture.detectChanges();

    button()!.click();
    fixture.detectChanges();
    expect(el.querySelector('h1')?.textContent).toContain('Checking status…');

    await respond(health());
    expect(el.querySelector('h1')?.textContent).toContain('dctri is running');
  });

  it('keeps a single atomic status region', async () => {
    await respond(health());
    const regions = el.querySelectorAll('[role="status"]');
    expect(regions.length).toBe(1);
    expect(regions[0].getAttribute('aria-atomic')).toBe('true');
  });
});
