import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { Subject } from 'rxjs';

import { ContainerRow, ListContainersResult } from '../core/containers/containers.model';
import { ContainersService } from '../core/containers/containers.service';
import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
import { RuntimeState } from '../core/runtime/runtime.model';
import { ContainersPage } from './containers-page';

const NGINX_HEX = 'a8758716bb6aa4d90071160d27028fe4eaee7ce8166221a97d30440c8eac2be6';

function ctr(over: Partial<ContainerRow>): ContainerRow {
  return {
    id: over.name ?? 'x',
    name: 'x',
    image: 'nginx:1.25.3',
    imageId: `sha256:${NGINX_HEX}`,
    imageExists: true,
    state: 'running',
    status: 'Up 3 days',
    ports: [],
    composeProject: '',
    created: '2026-12-03T09:00:00Z',
    ...over,
  };
}

const web = ctr({
  name: 'web',
  ports: ['0.0.0.0:80→80', '0.0.0.0:443→443'],
  composeProject: 'blog',
});
const db = ctr({
  name: 'db',
  image: 'postgres:16.1',
  imageId: 'sha256:d2c9',
  composeProject: 'blog',
});
const backup = ctr({
  name: 'backup',
  image: 'restic/restic:0.16.4',
  state: 'paused',
  status: 'Up 5 days (Paused)',
});
const ha = ctr({
  name: 'homeassistant',
  image: 'ghcr.io/home-assistant/home-assistant:2024.1',
  state: 'exited',
  status: 'Exited (1) 2 hours ago',
});
const oldRedis = ctr({
  name: 'old-redis',
  image: 'redis:latest',
  imageId: 'sha256:gone',
  imageExists: false,
  state: 'exited',
  created: null,
});
const fresh = ctr({ name: 'fresh', state: 'created', status: 'Created' });

describe('ContainersPage', () => {
  let harness: RouterTestingHarness;
  let el: HTMLElement;
  let responses: Subject<ListContainersResult>[];
  let list: ReturnType<typeof vi.fn>;
  let runtime: ReturnType<typeof signal<RuntimeState>>;

  async function open(url = '/containers') {
    responses = [];
    list = vi.fn(() => {
      const s = new Subject<ListContainersResult>();
      responses.push(s);
      return s;
    });
    runtime = signal<RuntimeState>({ kind: 'up', info: { runtime: 'docker', version: '27.3.1' } });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          { path: 'containers', component: ContainersPage },
          { path: 'images/:id', children: [] },
        ]),
        { provide: ContainersService, useValue: { list } },
        { provide: RuntimeStatusService, useValue: { state: runtime.asReadonly() } },
      ],
    });
    harness = await RouterTestingHarness.create();
    document.body.appendChild(harness.fixture.nativeElement);
    await harness.navigateByUrl(url);
    el = harness.routeNativeElement!;
  }

  afterEach(() => (harness?.fixture.nativeElement as HTMLElement | undefined)?.remove());

  async function answer(r: ListContainersResult) {
    const s = responses.at(-1)!;
    s.next(r);
    s.complete();
    await harness.fixture.whenStable();
  }
  const ok = (...containers: ContainerRow[]) => answer({ kind: 'ok', containers });

  const text = (sel: string) => el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim();
  const names = () =>
    Array.from(el.querySelectorAll('tbody td.name')).map((td) => td.textContent?.trim());
  const toggle = () => el.querySelector<HTMLInputElement>('input[role=switch]');
  const url = () => TestBed.inject(Router).url;
  async function click(target: HTMLElement) {
    target.click();
    await harness.fixture.whenStable();
  }

  it('shows skeleton rows while loading and focuses the heading', async () => {
    await open();
    expect(el.querySelector('[aria-busy=true]')).toBeTruthy();
    expect(text('.sr-only')).toBe('Loading containers…');
    expect(toggle()).toBeNull();
    expect(document.activeElement).toBe(el.querySelector('h1'));
  });

  it('shows name, image, state, status, ports, compose project and created (AC 1, 3)', async () => {
    await open();
    await ok(web, ha);
    const row = (n: number, sel: string) =>
      el.querySelector(`tbody tr:nth-child(${n}) ${sel}`)?.textContent?.trim();
    expect(row(1, 'td.name')).toBe('web');
    expect(row(1, '.ref-name')).toBe('nginx:1.25.3');
    expect(el.querySelector('tbody tr:nth-child(1) .ref-prefix')).toBeNull(); // official image: no prefix
    expect(row(1, 'app-status-chip')).toBe('running');
    expect(row(1, '.status')).toBe('Up 3 days');
    expect(
      Array.from(el.querySelectorAll('tbody tr:nth-child(1) td.ports code')).map(
        (c) => c.textContent,
      ),
    ).toEqual(['0.0.0.0:80→80', '0.0.0.0:443→443']);
    const cells = el.querySelectorAll('tbody tr:nth-child(1) td');
    expect(cells[4].textContent?.trim()).toBe('blog');
    expect(cells[5].textContent?.trim()).toBe('2026-12-03');
    expect(el.querySelector('app-status-chip')?.classList).toContain('ok');
    // A registry/namespace path goes on its own muted line under name:tag.
    expect(row(2, '.ref-name')).toBe('home-assistant:2024.1');
    expect(row(2, '.ref-prefix')).toBe('ghcr.io/home-assistant/');
    expect(row(2, '.status')).toBe('Exited (1) 2 hours ago');
    expect(Array.from(el.querySelectorAll('thead th')).map((th) => th.textContent?.trim())).toEqual(
      ['Name', 'Image', 'State', 'Ports', 'Compose project', 'Created'],
    );
    expect(text('.summary')).toBe('2 containers, 1 running.');
  });

  it('shows — for no ports, no compose project and an unknown date', async () => {
    await open();
    await ok(oldRedis);
    const nones = Array.from(el.querySelectorAll('tbody .none')).map((n) =>
      n.getAttribute('aria-label'),
    );
    expect(nones).toEqual(['None', 'None', 'Unknown']);
  });

  it('links an image on the host to its detail page, and not one that is gone (AC 4)', async () => {
    await open();
    await ok(web, oldRedis);
    const link = el.querySelector<HTMLAnchorElement>('td.img a')!;
    expect(link.getAttribute('href')).toBe(`/images/${NGINX_HEX}`);
    expect(link.getAttribute('aria-label')).toBe('Open image nginx:1.25.3');
    expect(el.querySelectorAll('td.img a')).toHaveLength(1);
    expect(text('td.img .gone .ref-name')).toBe('redis:latest');
    expect(text('td.img .gone .hint')).toBe('not on host');
    await click(link);
    expect(url()).toBe(`/images/${NGINX_HEX}`);
  });

  it('lists live containers first, then the rest, each by name', async () => {
    await open();
    await ok(ha, web, fresh, db, backup);
    expect(names()).toEqual(['backup', 'db', 'web', 'fresh', 'homeassistant']);
    expect(text('.summary')).toBe('5 containers, 2 running.');
  });

  it('starts with Show stopped on and hides stopped containers when turned off (AC 2)', async () => {
    await open();
    await ok(ha, web, fresh, backup);
    expect(toggle()!.checked).toBe(true);
    toggle()!.checked = false;
    toggle()!.dispatchEvent(new Event('change'));
    await harness.fixture.whenStable();
    expect(url()).toBe('/containers?stopped=0');
    expect(names()).toEqual(['backup', 'web']); // paused stays, like docker ps
    expect(text('.summary')).toBe('4 containers, 1 running. Hiding 2 stopped.');

    toggle()!.checked = true;
    toggle()!.dispatchEvent(new Event('change'));
    await harness.fixture.whenStable();
    expect(url()).toBe('/containers');
    expect(names()).toHaveLength(4);
  });

  it('reads Show stopped off from ?stopped=0', async () => {
    await open('/containers?stopped=0');
    await ok(ha, web);
    expect(toggle()!.checked).toBe(false);
    expect(names()).toEqual(['web']);
  });

  it('offers Show stopped when filtering leaves nothing', async () => {
    await open('/containers?stopped=0');
    await ok(ha, oldRedis);
    expect(text('.empty h2')).toBe('No running containers.');
    expect(text('.empty p')).toBe('Turn on Show stopped to see all 2.');
    expect(text('.summary')).toBe('2 containers, 0 running. Hiding 2 stopped.');
    await click(el.querySelector<HTMLButtonElement>('.empty button.show')!);
    expect(url()).toBe('/containers');
    expect(names()).toEqual(['homeassistant', 'old-redis']);
  });

  it('shows the empty state without the toggle when there are no containers (AC 5)', async () => {
    await open();
    await ok();
    expect(text('.empty h2')).toBe('No containers on this host.');
    expect(toggle()).toBeNull();
    expect(text('.summary')).toBe('Every container on this host, running or stopped.');
  });

  it('shows a server error, and Try again loads again', async () => {
    await open();
    await answer({ kind: 'failed', reason: 'server' });
    expect(text('app-banner')).toContain('Couldn’t load containers.');
    expect(text('app-banner')).toContain('docker compose logs dctri');
    await click(el.querySelector<HTMLButtonElement>('app-banner button')!);
    expect(list).toHaveBeenCalledTimes(2);
    await ok(web);
    expect(names()).toEqual(['web']);
  });

  it('shows an unreachable error', async () => {
    await open();
    await answer({ kind: 'failed', reason: 'unreachable' });
    expect(text('app-banner')).toContain('docker compose ps');
  });

  it('says the list is unavailable while the runtime is down, and reloads when it is back', async () => {
    await open();
    runtime.set({ kind: 'down' });
    await answer({ kind: 'runtime-down' });
    expect(text('.unavailable')).toBe('Container list unavailable until the runtime is reachable.');
    runtime.set({ kind: 'up', info: { runtime: 'docker', version: '27.3.1' } });
    await harness.fixture.whenStable();
    expect(list).toHaveBeenCalledTimes(2);
    await ok(web);
    expect(names()).toEqual(['web']);
  });
});
