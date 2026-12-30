import { signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MatDialog } from '@angular/material/dialog';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { Subject } from 'rxjs';

import { ImageSummary, ListImagesResult } from '../core/images/images.model';
import { ImagesService } from '../core/images/images.service';
import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
import { RuntimeState } from '../core/runtime/runtime.model';
import { ScanStatusService } from '../core/scans/scan-status.service';
import { EnqueueResult, ScanJob } from '../core/scans/scans.model';
import { job } from '../core/scans/scans.fixtures';
import { DeleteSelectedDialog } from './delete-selected-dialog';
import { DeleteUnusedDialog } from './delete-unused-dialog';
import { FEEDBACK_MS, ImagesPage, NOW_TICK_MS, feedbackFor, prunedText } from './images-page';
import { PruneImagesDialog } from './prune-images-dialog';
import { ScanAllDialog, ScanAllDialogResult } from './scan-all-dialog';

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
  let latest: ReturnType<typeof signal<ReadonlyMap<string, ScanJob>>>;
  let succeeded: ReturnType<typeof signal<ReadonlyMap<string, ScanJob>>>;
  let route: { snapshot: { queryParamMap: ReturnType<typeof convertToParamMap> } };
  let scanCalls: Subject<EnqueueResult>[];
  let scan: ReturnType<typeof vi.fn>;
  let loadScans: ReturnType<typeof vi.fn>;
  let dialogClosed: Subject<ScanAllDialogResult>;
  let openDialog: ReturnType<typeof vi.fn>;

  beforeEach(async () => {
    responses = [];
    list = vi.fn(() => {
      const s = new Subject<ListImagesResult>();
      responses.push(s);
      return s;
    });
    runtime = signal<RuntimeState>({ kind: 'up', info: { runtime: 'docker', version: '27.3.1' } });
    latest = signal<ReadonlyMap<string, ScanJob>>(new Map());
    succeeded = signal<ReadonlyMap<string, ScanJob>>(new Map());
    route = { snapshot: { queryParamMap: convertToParamMap({}) } };
    scanCalls = [];
    scan = vi.fn(() => {
      const s = new Subject<EnqueueResult>();
      scanCalls.push(s);
      return s;
    });
    loadScans = vi.fn();
    dialogClosed = new Subject<ScanAllDialogResult>();
    openDialog = vi.fn(() => ({ afterClosed: () => dialogClosed }));
    await TestBed.configureTestingModule({
      imports: [ImagesPage],
      providers: [
        provideRouter([]),
        { provide: ActivatedRoute, useValue: route },
        { provide: ImagesService, useValue: { list } },
        { provide: RuntimeStatusService, useValue: { state: runtime.asReadonly() } },
        {
          provide: ScanStatusService,
          useValue: {
            latest: latest.asReadonly(),
            succeeded: succeeded.asReadonly(),
            scan,
            load: loadScans,
          },
        },
        { provide: MatDialog, useValue: { open: openDialog } },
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
  // The story 008 columns; the scan columns (story 011) have their own tests.
  const rows = () =>
    Array.from(el.querySelectorAll('tbody tr:not(.errrow)')).map((tr) =>
      Array.from(tr.querySelectorAll('td:not(.sel):not(.scan):not(.act)')).map((td) =>
        td.textContent?.trim(),
      ),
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
    expect(text('[aria-busy=true] .sr-only')).toBe('Loading images…');
    expect(search().disabled).toBe(true);
    expect(toggle().disabled).toBe(true);
    expect(document.activeElement).toBe(el.querySelector('h1'));
  });

  it('shows each image with repository, tag, short ID, size, created and containers (AC 1)', async () => {
    await ok(postgres);
    expect(Array.from(el.querySelectorAll('th')).map((th) => th.textContent?.trim())).toEqual([
      '',
      'Repository',
      'Tag',
      'Image ID',
      'Size',
      'Created',
      'Containers',
      'Latest scan',
      'Actions',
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

  describe('scanning (story 011)', () => {
    const cell = (i: number) =>
      el
        .querySelectorAll('tbody tr:not(.errrow) td.scan')
        [i]?.textContent?.replace(/\s+/g, ' ')
        .trim();
    const rowButton = (i: number) =>
      el.querySelectorAll<HTMLButtonElement>('tbody tr:not(.errrow) button.scan-row')[i];
    const boxes = () => Array.from(el.querySelectorAll<HTMLInputElement>('tbody input.cb'));
    const button = (cls: string) => el.querySelector<HTMLButtonElement>(`button.${cls}`)!;
    async function setLatest(...jobs: ScanJob[]) {
      latest.set(new Map(jobs.map((j) => [j.imageId, j])));
      await fixture.whenStable();
    }
    async function answerScan(r: EnqueueResult) {
      scanCalls.at(-1)!.next(r);
      scanCalls.at(-1)!.complete();
      await fixture.whenStable();
    }
    const created = (j: ScanJob) => ({ ...j, created: true });

    it('loads the latest scans on open and on Refresh', async () => {
      expect(loadScans).toHaveBeenCalledTimes(1);
      await ok(postgres);
      button('refresh').click();
      expect(loadScans).toHaveBeenCalledTimes(2);
    });

    it('shows each Latest scan state (AC 1, AC 4)', async () => {
      await ok(postgres, nginx, homeAssistant, {
        ...dangling,
        tags: [{ repository: 'z', tag: '1' }],
      });
      await setLatest(
        job({
          imageId: homeAssistant.id,
          status: 'succeeded',
          counts: { critical: 1, high: 2, medium: 0, low: 0, unknown: 0 },
        }),
        job({ imageId: NGINX_ID, status: 'running' }),
        job({ imageId: postgres.id, status: 'queued' }),
        job({ imageId: dangling.id, status: 'failed', error: 'No such image' }),
      );
      expect(cell(0)).toContain('C 1');
      expect(cell(1)).toBe('Scanning…');
      expect(cell(2)).toBe('Scanning…'); // nginx:latest shares the image
      expect(cell(3)).toBe('Queued');
      expect(cell(4)).toBe('Scan failed');
      expect(rowButton(1).getAttribute('aria-disabled')).toBe('true');
      expect(rowButton(1).title).toBe('Already queued');
      expect(rowButton(4).textContent?.trim()).toBe('Retry');
      expect(rowButton(0).getAttribute('aria-label')).toBe(
        'Scan ghcr.io/home-assistant/home-assistant:2024.1',
      );
    });

    it('shows Not scanned for an image with no job', async () => {
      await ok(postgres);
      expect(cell(0)).toBe('Not scanned');
      expect(rowButton(0).textContent?.trim()).toBe('Scan');
    });

    it('opens and closes the error row of a failed scan (AC 4)', async () => {
      await ok(postgres);
      await setLatest(
        job({ imageId: postgres.id, status: 'failed', error: 'run error: No such image' }),
      );
      const chip = el.querySelector<HTMLButtonElement>('button.failed')!;
      expect(chip.title).toBe('run error: No such image');
      chip.click();
      await fixture.whenStable();
      expect(text('tr.errrow pre')).toBe('run error: No such image');
      expect(el.querySelector('button.failed')?.getAttribute('aria-expanded')).toBe('true');
      expect(el.querySelector('tr.errrow app-scan-error')?.id).toBe(
        el.querySelector('button.failed')?.getAttribute('aria-controls'),
      );
      el.querySelector<HTMLButtonElement>('button.failed')!.click();
      await fixture.whenStable();
      expect(el.querySelector('tr.errrow')).toBeNull();
    });

    it('Scan on a row queues that image and shows Queued without a reload (AC 1)', async () => {
      await ok(postgres);
      rowButton(0).click();
      expect(scan).toHaveBeenCalledWith([postgres.id]);
      const queued = job({ imageId: postgres.id, status: 'queued' });
      latest.set(new Map([[postgres.id, queued]])); // ScanStatusService merges at once
      await answerScan({ kind: 'ok', jobs: [created(queued)], missing: [] });
      expect(cell(0)).toBe('Queued');
      expect(text('.scan-status app-banner')).toBe('Queued 1 scan.');
      expect(list).toHaveBeenCalledTimes(1);
    });

    it('does nothing when Scan is pressed on an image already queued', async () => {
      await ok(postgres);
      await setLatest(job({ imageId: postgres.id, status: 'queued' }));
      rowButton(0).click();
      expect(scan).not.toHaveBeenCalled();
    });

    it('selects by image id and Scan selected queues each image once (AC 2)', async () => {
      await ok(postgres, nginx);
      expect(button('scan-selected')).toBeNull();
      expect(text('app-selection-bar')).toBe('Tick images to scan or delete several at once.');
      boxes()[0].click(); // nginx:1.25.3
      await fixture.whenStable();
      expect(boxes().map((b) => b.checked)).toEqual([true, true, false]);
      boxes()[2].click(); // postgres
      await fixture.whenStable();
      expect(text('app-selection-bar .text')).toBe('2 images selected');
      button('scan-selected').click();
      await fixture.whenStable();
      expect(scan).toHaveBeenCalledWith([NGINX_ID, postgres.id]);
      expect(button('scan-selected').textContent?.trim()).toBe('Queuing…');
      await answerScan({
        kind: 'ok',
        jobs: [created(job({ imageId: NGINX_ID })), created(job({ imageId: postgres.id }))],
        missing: [],
      });
      expect(boxes().every((b) => !b.checked)).toBe(true);
      expect(text('.scan-status app-banner')).toBe('Queued 2 scans.');
      expect(button('scan-selected')).toBeNull();
      expect(document.activeElement).toBe(el.querySelector('h1'));
    });

    it('Delete selected offers unused images with all their tags and keeps those in use', async () => {
      const spare = { ...nginx, containers: 0 };
      await ok(postgres, spare, dangling);
      boxes()[0].click(); // nginx:1.25.3 also ticks nginx:latest
      boxes()[2].click(); // postgres
      await fixture.whenStable();
      await type('postgres'); // a tick the search hides still counts
      const del = button('delete-selected');
      await fixture.componentInstance.openDeleteSelected(del);
      const [component, config] = openDialog.mock.calls[0];
      expect(component).toBe(DeleteSelectedDialog);
      expect(config.data.images.map((i: { names: string[] }) => i.names)).toEqual([
        ['nginx:1.25.3', 'nginx:latest'],
      ]);
      expect(config.data.inUse.map((i: { id: string }) => i.id)).toEqual([postgres.id]);
      (dialogClosed as Subject<unknown>).next(undefined);
      expect(list).toHaveBeenCalledTimes(1);
      expect(document.activeElement).toBe(del);
      (dialogClosed as Subject<unknown>).next('changed');
      expect(list).toHaveBeenCalledTimes(2);
      expect(document.activeElement).toBe(el.querySelector('h1'));
      await ok(postgres, dangling);
      expect(text('app-selection-bar .text')).toBe('1 image selected');
    });

    it('the header checkbox selects every visible row and shows a mixed state', async () => {
      await ok(postgres, nginx);
      const header = el.querySelector<HTMLInputElement>('thead input.cb')!;
      boxes()[2].click();
      await fixture.whenStable();
      expect(header.indeterminate).toBe(true);
      header.click();
      await fixture.whenStable();
      expect(boxes().every((b) => b.checked)).toBe(true);
      expect(header.checked).toBe(true);
      header.click();
      await fixture.whenStable();
      expect(boxes().some((b) => b.checked)).toBe(false);
    });

    it('keeps the selection and shows an error when queuing fails', async () => {
      await ok(postgres);
      boxes()[0].click();
      await fixture.whenStable();
      button('scan-selected').click();
      await answerScan({ kind: 'failed', reason: 'unreachable' });
      expect(boxes()[0].checked).toBe(true);
      const alert = el.querySelector('app-banner[role=alert]');
      expect(alert?.textContent).toContain('Couldn’t queue scans.');
      expect(alert?.textContent).toContain('docker compose ps');
      button('scan-selected').click();
      await answerScan({ kind: 'failed', reason: 'server' });
      expect(el.querySelector('app-banner[role=alert]')?.textContent).toContain(
        'docker compose logs dctri',
      );
    });

    it('switches to the runtime-down state on 503', async () => {
      await ok(postgres);
      rowButton(0).click();
      await answerScan({ kind: 'runtime-down' });
      expect(text('.unavailable')).toBe('Image list unavailable until the runtime is reachable.');
      expect(el.querySelector('button.scan-all')).toBeNull();
      expect(el.querySelector('button.scan-selected')).toBeNull();
    });

    it('Delete unused and Prune need something to delete', async () => {
      await ok(postgres, nginx);
      for (const cls of ['delete-unused', 'prune'])
        expect(el.querySelector<HTMLButtonElement>(`button.${cls}`)!.disabled).toBe(true);
    });

    it('Delete unused offers every unused image and reloads the list after', async () => {
      const spare = { ...postgres, containers: 0 };
      await ok(spare, nginx, dangling);
      await fixture.componentInstance.openDeleteUnused();
      const [component, config] = openDialog.mock.calls[0];
      expect(component).toBe(DeleteUnusedDialog);
      expect(config.data.images.map((i: { id: string }) => i.id)).toEqual([spare.id, dangling.id]);
      (dialogClosed as Subject<unknown>).next('changed');
      expect(list).toHaveBeenCalledTimes(2);
    });

    it('Prune offers only untagged images, says what went and reloads', async () => {
      await ok({ ...postgres, containers: 0 }, nginx, dangling);
      await fixture.componentInstance.openPrune();
      const [component, config] = openDialog.mock.calls[0];
      expect(component).toBe(PruneImagesDialog);
      expect(config.data.images.map((i: { id: string }) => i.id)).toEqual([dangling.id]);
      (dialogClosed as Subject<unknown>).next({ kind: 'ok', removed: 1, reclaimed: 96_400_000 });
      await fixture.whenStable();
      expect(text('.scan-feedback')).toBe(
        'Deleted 1 untagged image. The engine reports 96.4 MB freed.',
      );
      expect(list).toHaveBeenCalledTimes(2);
      expect(prunedText({ removed: 0, reclaimed: 0 })).toBe(
        'There were no untagged images to delete.',
      );
    });

    it('Scan all asks first with every tagged image, then reports the result (AC 3)', async () => {
      await ok(postgres, nginx, dangling);
      await fixture.componentInstance.openScanAll();
      expect(openDialog).toHaveBeenCalledWith(
        ScanAllDialog,
        expect.objectContaining({ data: { ids: [NGINX_ID, postgres.id] } }),
      );
      dialogClosed.next({
        kind: 'ok',
        jobs: [created(job({ imageId: NGINX_ID })), created(job({ imageId: postgres.id }))],
        missing: [],
      });
      await fixture.whenStable();
      expect(text('.scan-status app-banner')).toBe('Queued 2 scans.');
    });

    it('Scan all cancelled changes nothing', async () => {
      await ok(postgres);
      await fixture.componentInstance.openScanAll();
      dialogClosed.next(undefined);
      await fixture.whenStable();
      expect(el.querySelector('app-banner')).toBeNull();
    });

    it('disables Scan all when there are no tagged images', async () => {
      await ok(dangling);
      expect(button('scan-all').disabled).toBe(true);
    });

    it('clears ok feedback after a few seconds', async () => {
      await ok(postgres);
      vi.useFakeTimers();
      try {
        rowButton(0).click();
        scanCalls[0].next({
          kind: 'ok',
          jobs: [created(job({ imageId: postgres.id }))],
          missing: [],
        });
        fixture.detectChanges();
        expect(text('.scan-status app-banner')).toBe('Queued 1 scan.');
        vi.advanceTimersByTime(FEEDBACK_MS);
        fixture.detectChanges();
        expect(el.querySelector('.scan-status app-banner')).toBeNull();
      } finally {
        vi.useRealTimers();
      }
    });

    it('announces a finished scan in the status region', async () => {
      await ok(postgres);
      await setLatest(job({ imageId: postgres.id, imageRef: 'postgres:16.1', status: 'running' }));
      await setLatest(
        job({
          imageId: postgres.id,
          imageRef: 'postgres:16.1',
          status: 'succeeded',
          counts: { critical: 0, high: 2, medium: 0, low: 0, unknown: 0 },
        }),
      );
      expect(text('.scan-status .sr-only')).toBe(
        'postgres:16.1 scan finished: 0 critical, 2 high, 0 medium, 0 low, 0 unknown',
      );
    });
  });

  describe('severity summary (story 013)', () => {
    const counts = (critical: number, high: number, medium = 0, low = 0) => ({
      critical,
      high,
      medium,
      low,
      unknown: 0,
    });
    const ok1 = (imageId: string, c: ReturnType<typeof counts>, id = `ok-${imageId.slice(7, 9)}`) =>
      job({
        id,
        imageId,
        status: 'succeeded',
        finishedAt: new Date(Date.now() - 2.5 * 3_600_000).toISOString(),
        counts: c,
      });
    async function setSucceeded(...jobs: ScanJob[]) {
      succeeded.set(new Map(jobs.map((j) => [j.imageId, j])));
      await fixture.whenStable();
    }
    const repos = () => rows().map((r) => `${r[0]}:${r[1]}`);
    const sortButton = () => el.querySelector<HTMLButtonElement>('th button.sort')!;
    const button = (cls: string) => el.querySelector<HTMLButtonElement>(`button.${cls}`)!;
    const tiles = () =>
      Array.from(el.querySelectorAll('app-host-totals dl')).map((d) =>
        d.querySelector('dd b')?.textContent?.replace(/\s+/g, ' ').trim(),
      );

    it('keeps the last succeeded counts while a rescan runs (AC 1)', async () => {
      await ok(postgres);
      await setSucceeded(ok1(postgres.id, counts(1, 9)));
      latest.set(
        new Map([[postgres.id, job({ id: 'n', imageId: postgres.id, status: 'running' })]]),
      );
      await fixture.whenStable();
      const cell = el.querySelector('td.scan')!;
      expect(cell.querySelector('.sev.critical')?.textContent?.trim()).toBe('C 1');
      expect(cell.querySelector('time.when')?.textContent?.trim()).toBe('scanned 2 h ago');
      expect(cell.querySelector('app-status-chip')?.textContent?.trim()).toBe('Scanning…');
    });

    it('opens the error row for a failed rescan, keeping the counts', async () => {
      await ok(postgres);
      await setSucceeded(ok1(postgres.id, counts(0, 2)));
      latest.set(
        new Map([
          [postgres.id, job({ id: 'n', imageId: postgres.id, status: 'failed', error: 'boom' })],
        ]),
      );
      await fixture.whenStable();
      el.querySelector<HTMLButtonElement>('td.scan button.failed')!.click();
      await fixture.whenStable();
      expect(el.querySelector('tr.errrow')?.textContent).toContain('boom');
      expect(el.querySelector('td.scan .sev.high')?.textContent?.trim()).toBe('H 2');
    });

    it('sorts by severity from the Latest scan header and keeps it in the URL (AC 3)', async () => {
      const navigate = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
      await ok(postgres, nginx, homeAssistant);
      await setSucceeded(ok1(postgres.id, counts(1, 9)), ok1(NGINX_ID, counts(3, 18)));
      expect(repos()).toEqual([
        'ghcr.io/home-assistant/home-assistant:2024.1',
        'nginx:1.25.3',
        'nginx:latest',
        'postgres:16.1',
      ]);
      const th = sortButton().closest('th')!;
      expect(th.getAttribute('aria-sort')).toBeNull();
      expect(sortButton().getAttribute('aria-label')).toBe('Latest scan, sort by severity');

      sortButton().click();
      await fixture.whenStable();
      expect(repos()).toEqual([
        'nginx:1.25.3',
        'nginx:latest',
        'postgres:16.1',
        'ghcr.io/home-assistant/home-assistant:2024.1',
      ]);
      expect(th.getAttribute('aria-sort')).toBe('descending');
      expect(sortButton().classList).toContain('on');
      expect(navigate).toHaveBeenLastCalledWith(
        [],
        expect.objectContaining({
          queryParams: { sort: 'severity' },
          queryParamsHandling: 'merge',
          replaceUrl: true,
        }),
      );

      sortButton().click();
      await fixture.whenStable();
      expect(repos()[0]).toBe('ghcr.io/home-assistant/home-assistant:2024.1');
      expect(navigate).toHaveBeenLastCalledWith(
        [],
        expect.objectContaining({
          queryParams: { sort: null },
        }),
      );
    });

    it('starts in severity order from a ?sort=severity link', async () => {
      route.snapshot.queryParamMap = convertToParamMap({ sort: 'severity' });
      const f2 = TestBed.createComponent(ImagesPage);
      await f2.whenStable();
      responses.at(-1)!.next({ kind: 'ok', images: [postgres, nginx] });
      responses.at(-1)!.complete();
      succeeded.set(new Map([[postgres.id, ok1(postgres.id, counts(1, 0))]]));
      await f2.whenStable();
      const el2 = f2.nativeElement as HTMLElement;
      expect(el2.querySelector('td.repo')?.textContent?.trim()).toBe('postgres');
      expect(el2.querySelector('th[aria-sort=descending]')).not.toBeNull();
    });

    it('shows host totals over every image, whatever the filter (AC 4)', async () => {
      expect(el.querySelector('app-host-totals')?.getAttribute('aria-busy')).toBe('true');
      await ok(postgres, nginx, homeAssistant, dangling);
      await setSucceeded(
        ok1(postgres.id, counts(1, 9)),
        ok1(NGINX_ID, counts(3, 18)),
        ok1(dangling.id, counts(0, 1)),
      );
      expect(tiles()).toEqual(['3 / 4 of 4 images', '4', '28']);
      await type('zzz');
      expect(el.querySelector('app-host-totals')).not.toBeNull(); // no-match keeps the totals
      expect(tiles()[0]).toBe('3 / 4 of 4 images');
    });

    it('hides the totals on an empty host, runtime down and error', async () => {
      await ok();
      expect(el.querySelector('app-host-totals')).toBeNull();
      button('refresh').click();
      await answer({ kind: 'failed', reason: 'server' });
      expect(el.querySelector('app-host-totals')).toBeNull();
      button('refresh').click();
      await answer({ kind: 'runtime-down' });
      expect(el.querySelector('app-host-totals')).toBeNull();
    });

    it('refreshes "scanned … ago" every minute', async () => {
      vi.useFakeTimers();
      try {
        const f2 = TestBed.createComponent(ImagesPage);
        responses.at(-1)!.next({ kind: 'ok', images: [postgres] });
        responses.at(-1)!.complete();
        succeeded.set(new Map([[postgres.id, ok1(postgres.id, counts(0, 0))]]));
        f2.detectChanges();
        const when = () =>
          (f2.nativeElement as HTMLElement).querySelector('time.when')?.textContent?.trim();
        expect(when()).toBe('scanned 2 h ago');
        vi.setSystemTime(Date.now() + 3_600_000);
        vi.advanceTimersByTime(NOW_TICK_MS);
        f2.detectChanges();
        expect(when()).toBe('scanned 3 h ago');
        f2.destroy();
      } finally {
        vi.useRealTimers();
      }
    });
  });

  describe('feedbackFor', () => {
    it('says what was queued, already queued, and skipped', () => {
      expect(feedbackFor(2, 0, 0)).toEqual({ tone: 'ok', text: 'Queued 2 scans.' });
      expect(feedbackFor(1, 1, 0)).toEqual({
        tone: 'info',
        text: 'Queued 1 scan. 1 image was already queued.',
      });
      expect(feedbackFor(0, 2, 0)).toEqual({ tone: 'info', text: '2 images were already queued.' });
      expect(feedbackFor(1, 0, 1)).toEqual({
        tone: 'warn',
        text: 'Queued 1 scan. 1 image is no longer on this host and was skipped. Select Refresh to update the list.',
      });
      expect(feedbackFor(0, 0, 2)).toEqual({
        tone: 'warn',
        text: '2 images are no longer on this host and were skipped. Select Refresh to update the list.',
      });
      expect(feedbackFor(0, 0, 0)).toBeNull();
    });
  });
});
