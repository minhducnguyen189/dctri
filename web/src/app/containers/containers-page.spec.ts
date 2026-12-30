import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { Subject, of } from 'rxjs';

import { MatDialog } from '@angular/material/dialog';

import {
  ContainerActionResult,
  ContainerRow,
  ListContainersResult,
} from '../core/containers/containers.model';
import { ContainersService } from '../core/containers/containers.service';
import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
import { RuntimeState } from '../core/runtime/runtime.model';
import {
  NEW_CTR,
  NGINX_LOG,
  OLD_CTR,
  UPGRADE_ID,
  UPGRADE_SCAN,
  rollbackFailed,
  rolledBack,
  upgrade,
  upgraded,
  withLog,
} from '../core/upgrades/upgrades.fixtures';
import { GetUpgradeResult, ListUpgradesResult, Upgrade } from '../core/upgrades/upgrades.model';
import { UpgradesService } from '../core/upgrades/upgrades.service';
import { SCAN_POLL_MS } from '../core/scans/scans.model';
import { typeSearch } from '../shared/table-search/testing';
import { ContainersPage } from './containers-page';
import { UpgradeDialog, UpgradeDialogResult } from './upgrade-dialog';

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
    self: false,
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
  let act: ReturnType<typeof vi.fn>;
  let acts: Subject<ContainerActionResult>[];
  let dialogOpen: ReturnType<typeof vi.fn>;
  let dialogClosed: Subject<string | UpgradeDialogResult>;
  let upgradesNow: ListUpgradesResult;
  let listUpgrades: ReturnType<typeof vi.fn>;
  let getUpgrade: ReturnType<typeof vi.fn>;
  let runtime: ReturnType<typeof signal<RuntimeState>>;

  async function open(url = '/containers') {
    responses = [];
    list = vi.fn(() => {
      const s = new Subject<ListContainersResult>();
      responses.push(s);
      return s;
    });
    acts = [];
    act = vi.fn(() => {
      const s = new Subject<ContainerActionResult>();
      acts.push(s);
      return s;
    });
    dialogClosed = new Subject<string | UpgradeDialogResult>();
    listUpgrades = vi.fn(() => of(upgradesNow));
    getUpgrade = vi.fn(() => of<GetUpgradeResult>({ kind: 'ok', upgrade: withLog(rolledBack()) }));
    dialogOpen = vi.fn(() => ({ afterClosed: () => dialogClosed }));
    runtime = signal<RuntimeState>({ kind: 'up', info: { runtime: 'docker', version: '27.3.1' } });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          { path: 'containers', component: ContainersPage },
          { path: 'images/:id', children: [] },
          { path: 'scans/:id', children: [] },
        ]),
        { provide: ContainersService, useValue: { list, act } },
        { provide: UpgradesService, useValue: { list: listUpgrades, get: getUpgrade } },
        { provide: MatDialog, useValue: { open: dialogOpen } },
        { provide: RuntimeStatusService, useValue: { state: runtime.asReadonly() } },
      ],
    });
    harness = await RouterTestingHarness.create();
    document.body.appendChild(harness.fixture.nativeElement);
    await harness.navigateByUrl(url);
    el = harness.routeNativeElement!;
  }

  beforeEach(() => (upgradesNow = { kind: 'ok', upgrades: [] }));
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
      ['Name', 'Image', 'State', 'Ports', 'Compose project', 'Created', 'Actions'],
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
  describe('actions (story 019)', () => {
    const rowOf = (name: string) =>
      Array.from(el.querySelectorAll<HTMLTableRowElement>('tbody tr')).find(
        (tr) => tr.querySelector('td.name')?.textContent?.trim() === name,
      )!;
    const buttons = (name: string) =>
      Array.from(rowOf(name).querySelectorAll<HTMLButtonElement>('td.acts button'));
    const labels = (name: string) =>
      buttons(name).map(
        (b) => b.textContent!.trim() + (b.getAttribute('aria-disabled') === 'true' ? ' (off)' : ''),
      );
    const button = (name: string, action: string) =>
      rowOf(name).querySelector<HTMLButtonElement>(`button[data-action=${action}]`)!;
    async function settle(r: ContainerActionResult) {
      const s = acts.at(-1)!;
      s.next(r);
      s.complete();
      await harness.fixture.whenStable();
    }
    const dctri = ctr({ name: 'dctri', image: 'dctri:1.0.0', self: true });
    const dead = ctr({ name: 'zombie', state: 'dead', status: 'Dead' });

    it('shows the buttons each state allows, and a note on dctri’s own row (AC 1, 2, 3, 5)', async () => {
      await open();
      await ok(web, backup, ha, fresh, dctri, dead);
      expect(labels('web')).toEqual(['Stop', 'Restart', 'Upgrade', 'Remove (off)']);
      expect(labels('backup')).toEqual(['Stop', 'Upgrade (off)', 'Remove (off)']);
      expect(labels('homeassistant')).toEqual(['Start', 'Upgrade (off)', 'Remove']);
      expect(labels('fresh')).toEqual(['Start', 'Upgrade (off)', 'Remove']);
      expect(labels('zombie')).toEqual(['Remove']);
      expect(buttons('dctri')).toEqual([]);
      expect(rowOf('dctri').querySelector('td.acts')?.textContent?.trim()).toBe(
        'This is the dctri container',
      );
      const off = button('web', 'remove');
      expect(off.title).toBe('Stop the container first');
      expect(el.querySelector(`#${off.getAttribute('aria-describedby')}`)?.textContent).toBe(
        'Stop the container first',
      );
      expect(button('web', 'stop').getAttribute('aria-label')).toBe('Stop web');
      // Two disabled buttons in one row each say their own reason.
      const why = (action: string) =>
        el.querySelector(`#${button('backup', action).getAttribute('aria-describedby')}`)
          ?.textContent;
      expect(why('upgrade')).toBe('Only running containers can be upgraded');
      expect(why('remove')).toBe('Stop the container first');
    });

    it('ignores a click on a disabled Remove', async () => {
      await open();
      await ok(web);
      await click(button('web', 'remove'));
      expect(act).not.toHaveBeenCalled();
      expect(dialogOpen).not.toHaveBeenCalled();
    });

    it('stops: busy row, then banner, in-place refresh and focus on the row (AC 2)', async () => {
      await open();
      await ok(web, db);
      await click(button('web', 'stop'));
      expect(act).toHaveBeenCalledWith(web.id, 'stop');
      expect(labels('web')).toEqual([
        'Stopping… (off)',
        'Restart (off)',
        'Upgrade (off)',
        'Remove (off)',
      ]);
      expect(button('web', 'stop').getAttribute('aria-label')).toBe('Stopping web…');
      expect(rowOf('web').getAttribute('aria-busy')).toBe('true');
      expect(labels('db')).toEqual(['Stop', 'Restart', 'Upgrade', 'Remove (off)']); // other rows stay usable

      await settle({ kind: 'ok' });
      expect(text('app-banner.notice')).toBe('Stopped “web”.');
      expect(el.querySelector('app-banner.notice')?.getAttribute('role')).toBe('status');
      expect(list).toHaveBeenCalledTimes(2);
      expect(names()).toEqual(['db', 'web']); // the table stays while reloading: no skeleton
      expect(el.querySelector('table[aria-hidden]')).toBeNull();

      const stopped = { ...web, state: 'exited' as const, status: 'Exited (0) 1 second ago' };
      await ok(db, stopped);
      expect(labels('web')).toEqual(['Start', 'Upgrade (off)', 'Remove']);
      expect(document.activeElement).toBe(button('web', 'start'));
    });

    it('starts and restarts with their own copy (AC 1)', async () => {
      await open();
      await ok(ha, db);
      await click(button('homeassistant', 'start'));
      expect(text('button[data-action=start]')).toBe('Starting…');
      await settle({ kind: 'ok' });
      expect(text('app-banner.notice')).toBe('Started “homeassistant”.');
      await ok(ha, db);
      await click(button('db', 'restart'));
      expect(act).toHaveBeenLastCalledWith(db.id, 'restart');
      await settle({ kind: 'ok' });
      expect(text('app-banner.notice')).toBe('Restarted “db”.');
    });

    it('shows the engine’s message and still refreshes when an action fails (AC 4)', async () => {
      await open();
      await ok(ha);
      await click(button('homeassistant', 'start'));
      await settle({ kind: 'runtime-error', message: 'port is already allocated' });
      expect(text('app-banner.notice')).toBe(
        'Start “homeassistant” failed: port is already allocated',
      );
      expect(el.querySelector('app-banner.notice')?.getAttribute('role')).toBe('alert');
      expect(el.querySelector('app-banner.notice .msg')?.textContent).toBe(
        'port is already allocated',
      );
      expect(list).toHaveBeenCalledTimes(2);
    });

    it('says a vanished container no longer exists and focuses the heading', async () => {
      await open();
      await ok(web, db);
      await click(button('web', 'stop'));
      await settle({ kind: 'not-found' });
      expect(text('app-banner.notice')).toBe('“web” no longer exists.');
      await ok(db);
      expect(document.activeElement).toBe(el.querySelector('h1'));
    });

    it('switches to the runtime-down state without a banner', async () => {
      await open();
      await ok(web);
      await click(button('web', 'stop'));
      await settle({ kind: 'runtime-down' });
      expect(el.querySelector('app-banner.notice')).toBeNull();
      expect(text('.unavailable')).toBe(
        'Container list unavailable until the runtime is reachable.',
      );
    });

    it('opens the Remove dialog, then reports the removal (AC 3)', async () => {
      await open();
      await ok(ha);
      await click(button('homeassistant', 'remove'));
      expect(dialogOpen).toHaveBeenCalledTimes(1);
      expect(dialogOpen.mock.calls[0][1].data).toEqual({ container: ha });
      expect(labels('homeassistant')).toEqual(['Start (off)', 'Upgrade (off)', 'Remove (off)']);
      dialogClosed.next('removed');
      dialogClosed.complete();
      await harness.fixture.whenStable();
      expect(text('app-banner.notice')).toBe('Removed “homeassistant”.');
      expect(list).toHaveBeenCalledTimes(2);
      await ok();
      expect(document.activeElement).toBe(el.querySelector('h1'));
    });

    it('returns focus to Remove when the dialog is cancelled', async () => {
      await open();
      await ok(ha);
      const remove = button('homeassistant', 'remove');
      await click(remove);
      dialogClosed.next(undefined);
      dialogClosed.complete();
      await harness.fixture.whenStable();
      expect(list).toHaveBeenCalledTimes(1);
      expect(el.querySelector('app-banner.notice')).toBeNull();
      expect(document.activeElement).toBe(button('homeassistant', 'remove'));
    });

    it('refreshes after the dialog closes on an error it showed', async () => {
      await open();
      await ok(ha);
      await click(button('homeassistant', 'remove'));
      dialogClosed.next('failed');
      dialogClosed.complete();
      await harness.fixture.whenStable();
      expect(list).toHaveBeenCalledTimes(2);
      expect(el.querySelector('app-banner.notice')).toBeNull();
    });
  });

  describe('upgrades (story 021)', () => {
    const before = { ...web, id: OLD_CTR };
    const oldOne = ctr({
      name: 'web-dctri-old',
      id: OLD_CTR,
      state: 'exited',
      status: 'Exited (0) 12 seconds ago',
      composeProject: 'blog',
    });
    const newOne = { ...web, id: NEW_CTR, image: 'nginx:1.27.3', status: 'Up 8 seconds' };

    beforeEach(() => vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] }));
    afterEach(() => vi.useRealTimers());

    const rowOf = (name: string) =>
      Array.from(el.querySelectorAll<HTMLTableRowElement>('tr[data-id]')).find(
        (tr) => tr.querySelector('td.name')?.textContent?.trim() === name,
      )!;
    const actions = (name: string) =>
      rowOf(name).querySelector('td.acts')!.textContent!.replace(/\s+/g, ' ').trim();
    const upgradeButton = (name: string) =>
      rowOf(name).querySelector<HTMLButtonElement>('button[data-action=upgrade]')!;
    const notice = () => el.querySelector('app-banner.notice');
    const noticeText = () => notice()?.textContent?.replace(/\s+/g, ' ').trim();
    const live = () => Array.from(el.querySelectorAll('p[role=status]')).at(-1)!.textContent;
    async function poll(...upgrades: Upgrade[]) {
      upgradesNow = { kind: 'ok', upgrades };
      vi.advanceTimersByTime(SCAN_POLL_MS);
      await harness.fixture.whenStable();
    }
    async function closeDialog(r: UpgradeDialogResult) {
      dialogClosed.next(r);
      dialogClosed.complete();
      await harness.fixture.whenStable();
    }
    /** The page with an upgrade already running. */
    async function openRunning(u = upgrade()) {
      upgradesNow = { kind: 'ok', upgrades: [u] };
      await open();
      await ok(newOne, oldOne, db);
    }

    it('opens the dialog, then shows progress in place of the buttons (AC 1)', async () => {
      await open();
      await ok(before, db);
      await click(upgradeButton('web'));
      expect(dialogOpen.mock.calls[0][0]).toBe(UpgradeDialog);
      expect(dialogOpen.mock.calls[0][1].data).toEqual({ container: before });
      await closeDialog({
        kind: 'started',
        upgrade: upgrade({ step: 'stopping', newContainerId: '' }),
      });
      expect(actions('web')).toBe('Upgrading… step 1 of 5 Stopping the old container');
      expect(rowOf('web').getAttribute('aria-busy')).toBe('true');
      expect(live()).toBe('Upgrading web, step 1 of 5: Stopping the old container.');
      expect(document.activeElement).toBe(rowOf('web').querySelector('[data-upgrade]'));
      expect(actions('db')).toContain('Upgrade');
    });

    it('moves progress to the new container’s row, and focus with it', async () => {
      await open();
      await ok(before);
      await click(upgradeButton('web'));
      await closeDialog({
        kind: 'started',
        upgrade: upgrade({ step: 'stopping', newContainerId: '' }),
      });
      await ok(before);
      await poll(upgrade());
      await ok(newOne, oldOne);
      expect(actions('web')).toBe('Upgrading… step 4 of 5 Waiting until it is healthy');
      expect(actions('web-dctri-old')).toBe('Kept until “web” is ready');
      expect(document.activeElement).toBe(rowOf('web').querySelector('[data-upgrade]'));
      await poll(upgraded());
      await ok(newOne);
      expect(document.activeElement).toBe(rowOf('web').querySelector('button[data-action=stop]'));
    });

    it('reloads the containers only when an upgrade moved on', async () => {
      await openRunning(upgrade({ step: 'starting' }));
      const n = list.mock.calls.length;
      await poll(upgrade({ step: 'starting' }));
      expect(list).toHaveBeenCalledTimes(n);
      await poll(upgrade({ step: 'waiting' }));
      expect(list).toHaveBeenCalledTimes(n + 1);
    });

    it('polls while an upgrade runs, reports it, then stops (AC 1, AC 6)', async () => {
      await openRunning();
      await poll(upgraded());
      await ok(newOne, db);
      expect(noticeText()).toBe(
        'web upgraded to nginx:1.27.3. Scan of the new image queued. View scan',
      );
      expect(notice()!.getAttribute('role')).toBe('status');
      expect(notice()!.querySelector('a')!.getAttribute('href')).toBe(`/scans/${UPGRADE_SCAN}`);
      expect(actions('web')).toContain('Restart');
      expect(live()).toBe('');
      const n = listUpgrades.mock.calls.length;
      await poll(upgraded());
      expect(listUpgrades).toHaveBeenCalledTimes(n);
    });

    it('waits for an answer slower than the poll interval', async () => {
      await openRunning();
      const slow = new Subject<ListUpgradesResult>();
      listUpgrades.mockReturnValueOnce(slow);
      vi.advanceTimersByTime(2 * SCAN_POLL_MS);
      expect(slow.observed).toBe(true);
      slow.next({ kind: 'ok', upgrades: [upgraded()] });
      slow.complete();
      await harness.fixture.whenStable();
      expect(noticeText()).toContain('web upgraded');
    });

    it('keeps the last progress when a poll fails, and goes on polling', async () => {
      await openRunning();
      upgradesNow = { kind: 'failed' };
      vi.advanceTimersByTime(SCAN_POLL_MS);
      await harness.fixture.whenStable();
      expect(actions('web')).toContain('step 4 of 5');
      await poll(upgraded());
      expect(noticeText()).toContain('web upgraded');
    });

    it('brings the table back when a reload failed during the upgrade', async () => {
      await openRunning(upgrade({ step: 'starting' }));
      await poll(upgrade({ step: 'waiting' }));
      await answer({ kind: 'failed', reason: 'server' });
      expect(rowOf('web')).toBeUndefined();
      await poll(upgraded());
      await ok(newOne);
      expect(actions('web')).toContain('Upgrade');
    });

    it('shows a rollback, then why, with the log lines (AC 3)', async () => {
      await openRunning();
      await poll(upgrade({ step: 'rolling_back' }));
      await ok(newOne, oldOne);
      expect(actions('web')).toBe('Rolling back… Restoring nginx:1.25.3');
      expect(actions('web-dctri-old')).toBe('Being restored as “web”');
      await poll(rolledBack());
      await ok(before);
      expect(getUpgrade).toHaveBeenCalledWith(UPGRADE_ID);
      expect(notice()!.getAttribute('role')).toBe('alert');
      expect(noticeText()).toContain(
        'Upgrade failed — rolled back. web is running on nginx:1.25.3 again. The new container exited with code 1. Its last log lines:',
      );
      expect(notice()!.querySelector('pre.log')!.textContent).toBe(NGINX_LOG);
      expect(actions('web')).toContain('Upgrade');
    });

    it('lists the commands still needed when it couldn’t be restored', async () => {
      await openRunning();
      runtime.set({ kind: 'up', info: { runtime: 'podman', version: '5.7.0' } });
      await poll(rollbackFailed());
      await ok(oldOne);
      expect(noticeText()).toContain(
        'Upgrade failed, and web couldn’t be restored. The original container is still on the host as web-dctri-old: driver failed',
      );
      expect(notice()!.querySelector('pre.cmd')!.textContent).toBe(
        'podman rename web-dctri-old web\npodman start web',
      );
    });

    it('warns when the old container was kept', async () => {
      await openRunning();
      await poll(upgraded({ oldKept: true, error: 'has dependent containers' }));
      await ok(newOne, oldOne);
      expect(noticeText()).toBe(
        'web upgraded to nginx:1.27.3, but the old container couldn’t be removed. It is still here as web-dctri-old: has dependent containers Remove it before the next upgrade of web. Scan of the new image queued. View scan',
      );
    });

    it('has no banner for upgrades that ended before this page opened (AC 7)', async () => {
      upgradesNow = { kind: 'ok', upgrades: [upgraded({ triggeredBy: null })] };
      await open();
      await ok(newOne);
      expect(notice()).toBeNull();
      expect(text('app-recent-upgrades tbody')).toContain('(deleted user)');
    });

    it('returns focus to Upgrade on Cancel, and looks for an upgrade whose answer got lost', async () => {
      await open();
      await ok(before);
      await click(upgradeButton('web'));
      expect(actions('web')).toContain('Upgrade');
      const n = listUpgrades.mock.calls.length;
      await closeDialog(undefined);
      expect(document.activeElement).toBe(upgradeButton('web'));
      expect(listUpgrades).toHaveBeenCalledTimes(n + 1);
    });

    it('says so when the container is gone, and when the runtime is down', async () => {
      await open();
      await ok(before, db);
      await click(upgradeButton('web'));
      await closeDialog({ kind: 'gone' });
      expect(noticeText()).toBe('“web” no longer exists.');
      await ok(db);
      dialogClosed = new Subject();
      await click(upgradeButton('db'));
      await closeDialog({ kind: 'runtime-down' });
      expect(notice()).toBeNull();
      expect(text('.unavailable')).toContain('unavailable until the runtime');
    });

    it('finds the upgrade when another tab’s refuses an action', async () => {
      await open();
      await ok(before);
      await click(rowOf('web').querySelector<HTMLButtonElement>('button[data-action=stop]')!);
      upgradesNow = { kind: 'ok', upgrades: [upgrade()] };
      acts.at(-1)!.next({ kind: 'upgrading' });
      await harness.fixture.whenStable();
      expect(noticeText()).toBe('“web” is being upgraded. Wait until it finishes.');
      expect(actions('web')).toContain('step 4 of 5');
    });

    it('still shows containers when recent upgrades can’t be loaded', async () => {
      upgradesNow = { kind: 'failed' };
      await open();
      await ok(web);
      expect(text('app-recent-upgrades .error')).toContain('Couldn’t load recent upgrades.');
      expect(rowOf('web')).toBeTruthy();
      upgradesNow = { kind: 'ok', upgrades: [upgraded()] };
      await click(el.querySelector<HTMLButtonElement>('app-recent-upgrades .retry')!);
      expect(text('app-recent-upgrades tbody')).toContain('upgraded');
    });
  });

  it('searches name, image, state, port and project among the listed containers', async () => {
    await open('/containers?stopped=0');
    await ok(web, db, backup, ha);
    const search = async (q: string) => {
      typeSearch(el, q, 'Search containers');
      await harness.fixture.whenStable();
      return names();
    };
    expect(await search('WEB')).toEqual(['web']);
    expect(await search('postgres')).toEqual(['db']);
    expect(await search('paused')).toEqual(['backup']);
    expect(await search(':443')).toEqual(['web']);
    expect(await search('blog')).toEqual(['db', 'web']);
    expect(text('.count')).toBe('2 of 3 containers');
    // Only "Show stopped" counts as hiding stopped ones, not the search.
    expect(text('.summary')).toBe('4 containers, 2 running. Hiding 1 stopped.');
    expect(await search('homeassistant')).toEqual([]);
    expect(text('.no-match .title')).toBe('No containers match “homeassistant”.');
  });
});
