import { signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { Subject } from 'rxjs';

import { ImageSummary, ListImagesResult } from '../core/images/images.model';
import { ImagesService } from '../core/images/images.service';
import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
import { RuntimeState } from '../core/runtime/runtime.model';
import { ImagesPage } from './images-page';

const NGINX_ID = 'sha256:a8758716bb6aa4d90071160d27028fe4eaee7ce8166221a97d30440c8eac2be6';

const nginx: ImageSummary = {
  id: NGINX_ID,
  tags: [
    { repository: 'nginx', tag: '1.25.3' },
    { repository: 'nginx', tag: 'latest' },
  ],
  size: 187_000_000,
  created: '2024-02-14T10:21:07Z',
  containers: 2,
};
const postgres: ImageSummary = {
  id: 'sha256:d2c94e258dcb412d2c94e258dcb412',
  tags: [{ repository: 'postgres', tag: '16.1' }],
  size: 412_000_000,
  created: '2024-01-09T08:00:00Z',
  containers: 1,
};
const homeAssistant: ImageSummary = {
  id: 'sha256:5f1e0c7a9d225f1e0c7a9d22',
  tags: [{ repository: 'ghcr.io/home-assistant/home-assistant', tag: '2024.1' }],
  size: 1_600_000_000,
  created: '2024-01-03T08:00:00Z',
  containers: 1,
};
const dangling: ImageSummary = {
  id: 'sha256:0b1f3c9e77aa0b1f3c9e77aa',
  tags: [],
  size: 96_400_000,
  created: null,
  containers: 0,
};

describe('ImagesPage', () => {
  let fixture: ComponentFixture<ImagesPage>;
  let el: HTMLElement;
  let responses: Subject<ListImagesResult>[];
  let list: ReturnType<typeof vi.fn>;
  let runtime: ReturnType<typeof signal<RuntimeState>>;

  beforeEach(async () => {
    responses = [];
    list = vi.fn(() => {
      const s = new Subject<ListImagesResult>();
      responses.push(s);
      return s;
    });
    runtime = signal<RuntimeState>({ kind: 'up', info: { runtime: 'docker', version: '27.3.1' } });
    await TestBed.configureTestingModule({
      imports: [ImagesPage],
      providers: [
        provideRouter([]),
        { provide: ImagesService, useValue: { list } },
        { provide: RuntimeStatusService, useValue: { state: runtime.asReadonly() } },
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(ImagesPage);
    el = fixture.nativeElement as HTMLElement;
    document.body.appendChild(el);
    await fixture.whenStable();
  });

  afterEach(() => el.remove());

  async function answer(r: ListImagesResult) {
    const s = responses.at(-1)!;
    s.next(r);
    s.complete();
    await fixture.whenStable();
  }
  const ok = (...images: ImageSummary[]) => answer({ kind: 'ok', images });

  const text = (sel: string) => el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim();
  const rows = () =>
    Array.from(el.querySelectorAll('tbody tr')).map((tr) =>
      Array.from(tr.querySelectorAll('td')).map((td) => td.textContent?.trim()),
    );
  const search = () => el.querySelector<HTMLInputElement>('input[type=search]')!;
  const toggle = () => el.querySelector<HTMLInputElement>('input[role=switch]')!;
  async function type(value: string) {
    search().value = value;
    search().dispatchEvent(new Event('input'));
    await fixture.whenStable();
  }
  async function setUntagged(on: boolean) {
    toggle().checked = on;
    toggle().dispatchEvent(new Event('change'));
    await fixture.whenStable();
  }

  it('shows skeleton rows and a disabled toolbar while loading, and focuses the heading', () => {
    expect(list).toHaveBeenCalledTimes(1);
    expect(el.querySelector('[aria-busy=true]')).not.toBeNull();
    expect(text('.sr-only')).toBe('Loading images…');
    expect(search().disabled).toBe(true);
    expect(toggle().disabled).toBe(true);
    expect(document.activeElement).toBe(el.querySelector('h1'));
  });

  it('shows each image with repository, tag, short ID, size, created and containers (AC 1)', async () => {
    await ok(postgres);
    expect(Array.from(el.querySelectorAll('th')).map((th) => th.textContent?.trim())).toEqual([
      'Repository',
      'Tag',
      'Image ID',
      'Size',
      'Created',
      'Containers',
    ]);
    expect(rows()).toEqual([['postgres', '16.1', 'd2c94e258dcb', '412 MB', '2024-01-09', '1']]);
    expect(el.querySelector('code')?.getAttribute('title')).toBe(postgres.id);
    expect(el.querySelector('time')?.getAttribute('datetime')).toBe(postgres.created);
  });

  it('shows one row per tag with the same image ID, sorted (AC 2)', async () => {
    await ok(postgres, nginx, homeAssistant);
    expect(rows().map((r) => [r[0], r[1], r[2], r[5]])).toEqual([
      ['ghcr.io/home-assistant/home-assistant', '2024.1', '5f1e0c7a9d22', '1'],
      ['nginx', '1.25.3', 'a8758716bb6a', '2'],
      ['nginx', 'latest', 'a8758716bb6a', '2'],
      ['postgres', '16.1', 'd2c94e258dcb', '1'],
    ]);
    expect(text('.count')).toBe('4 images');
  });

  it('links every row to its image detail page', async () => {
    await ok(nginx, dangling);
    toggle().click();
    await fixture.whenStable();
    const links = Array.from(el.querySelectorAll<HTMLAnchorElement>('td.repo a')).map((a) => [
      a.getAttribute('href'),
      a.getAttribute('aria-label'),
    ]);
    const nginxHref = `/images/${NGINX_ID.replace('sha256:', '')}`;
    expect(links).toEqual([
      [nginxHref, 'Open image nginx:1.25.3'],
      [nginxHref, 'Open image nginx:latest'],
      ['/images/0b1f3c9e77aa0b1f3c9e77aa', 'Open untagged image 0b1f3c9e77aa'],
    ]);
  });

  it('hides untagged images until Show untagged is on (AC 3)', async () => {
    await ok(nginx, dangling);
    expect(toggle().checked).toBe(false);
    expect(rows()).toHaveLength(2);
    expect(text('.count')).toBe('2 images · 1 untagged hidden');

    await setUntagged(true);
    expect(rows()).toHaveLength(3);
    expect(rows()[2]).toEqual(['<none>', '<none>', '0b1f3c9e77aa', '96.4 MB', '—', '0']);
    expect(el.querySelector('tbody tr:last-child')?.classList).toContain('untagged');
    expect(text('.count')).toBe('3 images');

    await setUntagged(false);
    expect(rows()).toHaveLength(2);
  });

  it('filters on every keystroke by repository or tag (AC 4)', async () => {
    await ok(postgres, nginx, homeAssistant);
    await type('postg');
    expect(rows().map((r) => r[0])).toEqual(['postgres']);
    expect(text('.count')).toBe('1 of 4 images');

    await type('LATEST');
    expect(rows().map((r) => `${r[0]}:${r[1]}`)).toEqual(['nginx:latest']);

    await type('nginx:1.25');
    expect(rows().map((r) => `${r[0]}:${r[1]}`)).toEqual(['nginx:1.25.3']);
  });

  it('keeps focus in the search box when nothing matches, and Clear search resets it', async () => {
    await ok(postgres, nginx);
    search().focus();
    const input = search();
    await type('redis');
    expect(search()).toBe(input); // same element: typing isn't interrupted
    expect(document.activeElement).toBe(input);
    expect(el.querySelector('table')).toBeNull();
    expect(text('.empty h2')).toBe('No images match “redis”.');
    expect(text('.count')).toBe('0 of 3 images');

    (el.querySelector('button.clear') as HTMLButtonElement).click();
    await fixture.whenStable();
    expect(search().value).toBe('');
    expect(document.activeElement).toBe(search());
    expect(rows()).toHaveLength(3);
  });

  it('clears the search with Escape and with the × button', async () => {
    await ok(postgres, nginx);
    await type('postg');
    search().dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await fixture.whenStable();
    expect(search().value).toBe('');
    expect(rows()).toHaveLength(3);

    await type('postg');
    (el.querySelector('button.x') as HTMLButtonElement).click();
    await fixture.whenStable();
    expect(search().value).toBe('');
    expect(el.querySelector('button.x')).toBeNull();
  });

  it('shows the empty state when the host has no images (AC 5)', async () => {
    await ok();
    expect(text('.empty h2')).toBe('No images found on this host.');
    expect(el.querySelector('input[type=search]')).toBeNull();
    expect(el.querySelector('table')).toBeNull();
  });

  it('explains a host that only has untagged images', async () => {
    await ok(dangling, { ...dangling, id: 'sha256:other' });
    expect(text('.empty h2')).toBe('No tagged images.');
    expect(text('.empty p')).toBe(
      'This host has 2 untagged images. Turn on Show untagged to see them.',
    );
    await setUntagged(true);
    expect(rows()).toHaveLength(2);
  });

  it('shows a server error with Try again', async () => {
    await answer({ kind: 'failed', reason: 'server' });
    expect(text('app-banner')).toContain('Couldn’t load images.');
    expect(text('app-banner')).toContain('docker compose logs dctri');
    expect(el.querySelector('app-banner')?.getAttribute('role')).toBe('alert');

    (el.querySelector('button.retry') as HTMLButtonElement).click();
    await fixture.whenStable();
    expect(list).toHaveBeenCalledTimes(2);
    expect(el.querySelector('[aria-busy=true]')).not.toBeNull();
    await ok(postgres);
    expect(rows()).toHaveLength(1);
  });

  it('shows an unreachable error', async () => {
    await answer({ kind: 'failed', reason: 'unreachable' });
    expect(text('app-banner')).toContain('The server didn’t respond.');
    expect(text('app-banner')).toContain('docker compose ps');
  });

  it('says the list is unavailable while the runtime is down, and reloads when it is back', async () => {
    runtime.set({ kind: 'down' });
    await answer({ kind: 'runtime-down' });
    expect(text('.unavailable')).toBe('Image list unavailable until the runtime is reachable.');
    expect(el.querySelector('button.refresh')).toBeNull();
    expect(list).toHaveBeenCalledTimes(1);

    runtime.set({ kind: 'up', info: { runtime: 'docker', version: '27.3.1' } });
    await fixture.whenStable();
    expect(list).toHaveBeenCalledTimes(2);
    await ok(nginx);
    expect(rows()).toHaveLength(2);
  });

  it('does not reload on runtime changes when the list is already showing', async () => {
    await ok(nginx);
    runtime.set({ kind: 'up', info: { runtime: 'podman', version: '5.2.0' } });
    await fixture.whenStable();
    expect(list).toHaveBeenCalledTimes(1);
  });

  it('refreshes while keeping the rows and the search, and ignores a second click', async () => {
    await ok(postgres, nginx);
    await type('nginx');
    const refresh = el.querySelector('button.refresh') as HTMLButtonElement;
    refresh.click();
    await fixture.whenStable();
    expect(list).toHaveBeenCalledTimes(2);
    expect(rows()).toHaveLength(2);
    expect(text('button.refresh')).toBe('Refreshing…');
    expect(refresh.getAttribute('aria-disabled')).toBe('true');

    refresh.click();
    expect(list).toHaveBeenCalledTimes(2);

    await ok(postgres, nginx, { ...homeAssistant, tags: [{ repository: 'nginx', tag: 'alpine' }] });
    expect(rows().map((r) => r[1])).toEqual(['1.25.3', 'alpine', 'latest']);
    expect(text('button.refresh')).toBe('Refresh');
    expect(search().value).toBe('nginx');
  });

  it('renders 500 tags without trouble (non-functional budget smoke check)', async () => {
    const many: ImageSummary[] = Array.from({ length: 500 }, (_, i) => ({
      ...postgres,
      id: `sha256:${String(i).padStart(12, '0')}`,
      tags: [{ repository: `repo-${i}`, tag: 'latest' }],
    }));
    const start = performance.now();
    await ok(...many);
    expect(el.querySelectorAll('tbody tr')).toHaveLength(500);
    await type('repo-49');
    expect(el.querySelectorAll('tbody tr')).toHaveLength(11); // repo-49, repo-490…499
    expect(performance.now() - start).toBeLessThan(2000);
  });
});
