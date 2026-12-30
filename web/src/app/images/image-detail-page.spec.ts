import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { Subject } from 'rxjs';

import { GetImageResult, ImageDetail } from '../core/images/images.model';
import { ImagesService } from '../core/images/images.service';
import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
import { RuntimeState } from '../core/runtime/runtime.model';
import { typeSearch } from '../shared/table-search/testing';
import { ImageDetailPage } from './image-detail-page';
import { ImageOverview } from './image-overview';

const HEX = 'a8758716bb6aa4d90071160d27028fe4eaee7ce8166221a97d30440c8eac2be6';
const OTHER = 'b'.repeat(64);

const nginx: ImageDetail = {
  id: `sha256:${HEX}`,
  tags: [
    { repository: 'nginx', tag: '1.25.3' },
    { repository: 'nginx', tag: '1.25' },
  ],
  size: 187_000_000,
  created: '2026-11-28T10:00:00Z',
  containers: [
    { id: 'c1', name: 'web', state: 'running' },
    { id: 'c9', name: 'web-staging', state: 'exited' },
  ],
};

describe('ImageDetailPage', () => {
  let harness: RouterTestingHarness;
  let el: HTMLElement;
  let responses: Subject<GetImageResult>[];
  let get: ReturnType<typeof vi.fn>;
  let runtime: ReturnType<typeof signal<RuntimeState>>;

  beforeEach(async () => {
    responses = [];
    get = vi.fn(() => {
      const s = new Subject<GetImageResult>();
      responses.push(s);
      return s;
    });
    runtime = signal<RuntimeState>({ kind: 'up', info: { runtime: 'docker', version: '27.3.1' } });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          {
            path: 'images/:id',
            component: ImageDetailPage,
            children: [
              { path: '', pathMatch: 'full', component: ImageOverview },
              { path: 'upgrade', children: [] },
            ],
          },
          { path: 'images', children: [] },
          { path: 'containers', children: [] },
        ]),
        { provide: ImagesService, useValue: { get } },
        { provide: RuntimeStatusService, useValue: { state: runtime.asReadonly() } },
      ],
    });
    harness = await RouterTestingHarness.create();
    document.body.appendChild(harness.fixture.nativeElement);
    await harness.navigateByUrl(`/images/${HEX}`);
    el = harness.routeNativeElement!;
  });

  afterEach(() => (harness.fixture.nativeElement as HTMLElement).remove());

  async function answer(r: GetImageResult) {
    const s = responses.at(-1)!;
    s.next(r);
    s.complete();
    await harness.fixture.whenStable();
  }

  const text = (sel: string) => el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim();
  /** Each fact's value; a value made of several elements (tag pills, ID parts) joins them with spaces. */
  const facts = () =>
    Array.from(el.querySelectorAll('.facts dd')).map((d) =>
      d.children.length
        ? Array.from(d.children)
            .map((c) => c.textContent?.trim())
            .join(' ')
        : d.textContent?.trim(),
    );

  it('loads the image from the route id and focuses the heading while loading', () => {
    expect(get).toHaveBeenCalledWith(HEX);
    expect(text('h1 .sr-only')).toBe('Loading image…');
    expect(document.activeElement).toBe(el.querySelector('h1'));
  });

  it('shows tags, ID, size, created and the containers using it (AC 4)', async () => {
    await answer({ kind: 'ok', image: nginx });
    expect(text('h1')).toBe('nginx:1.25.3');
    expect(Array.from(el.querySelectorAll('.crumbs > *')).map((n) => n.textContent)).toEqual([
      'Images',
      '›',
      'nginx:1.25.3',
    ]);
    expect(el.querySelector('.crumbs a')?.getAttribute('href')).toBe('/images');
    expect(facts()).toEqual([
      'nginx:1.25.3 nginx:1.25',
      `a8758716bb6a sha256:${HEX}`,
      '187 MB',
      '2026-11-28',
      'nginx history',
    ]);
    expect(text('h2')).toBe('Used by 2 containers');
    const rows = Array.from(el.querySelectorAll('tbody tr')).map((tr) =>
      Array.from(tr.querySelectorAll('td')).map((td) => td.textContent?.trim()),
    );
    expect(rows).toEqual([
      ['web', 'running'],
      ['web-staging', 'exited'],
    ]);
  });

  it('shows an untagged image that no container uses', async () => {
    await answer({ kind: 'ok', image: { ...nginx, tags: [], containers: [], created: null } });
    expect(text('h1')).toBe('a8758716bb6a untagged');
    expect(facts()[0]).toBe('None');
    expect(facts()[3]).toBe('Unknown');
    expect(facts()[4]).toBe('—');
    expect(el.querySelector('.histlink')).toBeNull();
    expect(text('h2')).toBe('Used by 0 containers');
    expect(text('h2 + p')).toBe('No container uses this image.');
    expect(el.querySelector('table')).toBeNull();
  });

  it('links Scan history once per distinct repository, in natural order (story 014)', async () => {
    await answer({
      kind: 'ok',
      image: {
        ...nginx,
        tags: [
          { repository: 'nginx', tag: '1.27.3' },
          { repository: 'myreg.local:5000/nginx', tag: '1.27.3' },
          { repository: 'nginx', tag: 'latest' },
        ],
      },
    });
    const links = [...el.querySelectorAll<HTMLAnchorElement>('.histlink')];
    expect(links.map((a) => a.textContent?.trim())).toEqual([
      'myreg.local:5000/nginx history',
      'nginx history',
    ]);
    expect(links.map((a) => a.getAttribute('href'))).toEqual([
      '/scans/history?repo=myreg.local:5000%2Fnginx',
      '/scans/history?repo=nginx',
    ]);
  });

  it('shows Overview and Upgrade tabs once the image loads (story 016)', async () => {
    expect(el.querySelector('nav.tabs')).toBeNull();
    await answer({ kind: 'ok', image: nginx });
    const tabs = [...el.querySelectorAll<HTMLAnchorElement>('nav.tabs a')];
    expect(tabs.map((a) => [a.textContent?.trim(), a.getAttribute('href')])).toEqual([
      ['Overview', `/images/${HEX}`],
      ['Upgrade', `/images/${HEX}/upgrade`],
    ]);
    expect(tabs[0].getAttribute('aria-current')).toBe('page');
    expect(tabs[1].getAttribute('aria-current')).toBeNull();

    await harness.navigateByUrl(`/images/${HEX}/upgrade?tag=nginx:1.25`);
    expect(get).toHaveBeenCalledTimes(1); // switching tabs keeps the loaded image
    expect(tabs[0].getAttribute('aria-current')).toBeNull();
    expect(tabs[1].getAttribute('aria-current')).toBe('page');
    expect(tabs[1].classList).toContain('on');
    expect(el.querySelector('.facts')).toBeNull();
  });

  it('says one container in the singular', async () => {
    await answer({ kind: 'ok', image: { ...nginx, containers: [nginx.containers[0]] } });
    expect(text('h2')).toBe('Used by 1 container');
  });

  it('shows not found with links back', async () => {
    await answer({ kind: 'not-found' });
    expect(text('h1')).toBe('Image not found');
    expect(text('.empty h2')).toBe('Image not found on this host.');
    const links = Array.from(el.querySelectorAll('.empty a')).map((a) => a.getAttribute('href'));
    expect(links).toEqual(['/images', '/containers']);
  });

  it('shows an error, and Try again loads again', async () => {
    await answer({ kind: 'failed', reason: 'unreachable' });
    expect(text('app-banner')).toContain('Couldn’t load this image.');
    expect(text('app-banner')).toContain('docker compose ps');
    (el.querySelector('app-banner button') as HTMLButtonElement).click();
    await harness.fixture.whenStable();
    expect(get).toHaveBeenCalledTimes(2);
  });

  it('says details are unavailable while the runtime is down, and reloads when it is back', async () => {
    runtime.set({ kind: 'down' });
    await answer({ kind: 'runtime-down' });
    expect(text('.unavailable')).toBe('Image details unavailable until the runtime is reachable.');
    runtime.set({ kind: 'up', info: { runtime: 'docker', version: '27.3.1' } });
    await harness.fixture.whenStable();
    expect(get).toHaveBeenCalledTimes(2);
  });

  it('loads again when the route id changes', async () => {
    await answer({ kind: 'ok', image: nginx });
    await harness.navigateByUrl(`/images/${OTHER}`);
    expect(get).toHaveBeenLastCalledWith(OTHER);
  });

  it('searches the containers using the image by name and state', async () => {
    await answer({ kind: 'ok', image: nginx });
    for (const q of ['STAGING', 'exited']) {
      typeSearch(el, q);
      await harness.fixture.whenStable();
      expect([...el.querySelectorAll('td.name')].map((td) => td.textContent)).toEqual([
        'web-staging',
      ]);
    }
    expect(text('.count')).toBe('1 of 2 containers');
    expect(text('h2')).toBe('Used by 2 containers');
  });
});
