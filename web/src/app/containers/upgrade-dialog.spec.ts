import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { Router } from '@angular/router';
import { Subject } from 'rxjs';

import { ContainerRow } from '../core/containers/containers.model';
import {
  StartUpgradeResult,
  UpgradeOptionsResult,
  UpgradeProblem,
  UpgradeSource,
} from '../core/upgrades/upgrades.model';
import { OLD_CTR, upgrade, upgradeOption, upgradeSource } from '../core/upgrades/upgrades.fixtures';
import { UpgradesService } from '../core/upgrades/upgrades.service';
import { UpgradeDialog } from './upgrade-dialog';

describe('UpgradeDialog', () => {
  let fixture: ComponentFixture<UpgradeDialog>;
  let el: HTMLElement;
  let ref: { close: ReturnType<typeof vi.fn>; disableClose: boolean };
  let loads: Subject<UpgradeOptionsResult>;
  let starts: Subject<StartUpgradeResult>;
  let options: ReturnType<typeof vi.fn>;
  let start: ReturnType<typeof vi.fn>;
  let navigate: ReturnType<typeof vi.fn>;
  const web: ContainerRow = {
    id: OLD_CTR,
    name: 'web',
    image: 'nginx:1.25.3',
    imageId: 'sha256:c',
    imageExists: true,
    state: 'running',
    status: 'Up 3 days',
    ports: [],
    composeProject: 'blog',
    created: null,
    self: false,
  };

  beforeEach(async () => {
    ref = { close: vi.fn(), disableClose: false };
    options = vi.fn(() => (loads = new Subject()));
    start = vi.fn(() => (starts = new Subject()));
    navigate = vi.fn();
    await TestBed.configureTestingModule({
      imports: [UpgradeDialog],
      providers: [
        { provide: UpgradesService, useValue: { options, start } },
        { provide: Router, useValue: { navigate } },
        { provide: MatDialogRef, useValue: ref },
        { provide: MAT_DIALOG_DATA, useValue: { container: web } },
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(UpgradeDialog);
    el = fixture.nativeElement as HTMLElement;
    document.body.appendChild(el);
    await settle();
  });
  afterEach(() => el.remove());

  async function settle() {
    fixture.detectChanges();
    await fixture.whenStable();
  }
  async function loaded(over: Partial<UpgradeSource> = {}) {
    loads.next({ kind: 'ok', source: upgradeSource(over) });
    await settle();
  }
  async function started(r: StartUpgradeResult) {
    starts.next(r);
    await settle();
  }
  const clean = (e: Element | null | undefined) => e?.textContent?.replace(/\s+/g, ' ').trim();
  const text = (sel: string) => clean(el.querySelector(sel));
  const texts = (sel: string) => Array.from(el.querySelectorAll(sel)).map(clean);
  const radios = () => Array.from(el.querySelectorAll<HTMLInputElement>('input[type=radio]'));
  const button = (sel: string) => el.querySelector<HTMLButtonElement>(`button.${sel}`);
  async function click(sel: string) {
    button(sel)!.click();
    await settle();
  }
  const problem = (p: UpgradeProblem) => ({ kind: 'problem', problem: p }) as const;

  it('loading: says what it looks for, Upgrade not usable yet', async () => {
    expect(options).toHaveBeenCalledWith(OLD_CTR);
    expect(text('h2')).toBe('Upgrade “web”');
    expect(text('[role=status]')).toBe('Looking for other nginx builds on this host…');
    expect(button('go')!.getAttribute('aria-disabled')).toBe('true');
    await click('go');
    expect(start).not.toHaveBeenCalled();
  });

  it('lists the builds, newest preselected and focused, with what they fix and add', async () => {
    await loaded();
    expect(text('p')).toBe('Now on nginx:1.25.3.');
    expect(text('legend')).toBe('New image');
    expect(texts('.opt strong')).toEqual(['nginx:1.27.3', 'nginx:1.26.2', 'nginx:1.24.0']);
    expect(texts('.opt .t .d')).toEqual([
      'Built 2026-12-02',
      'Built 2026-08-14',
      'Built 2023-04-11 · older than the current image',
    ]);
    const pills = (n: number) =>
      Array.from(el.querySelectorAll('.opt')[n].querySelectorAll('.ln')).map((ln) =>
        [
          ln.firstChild?.textContent?.trim(),
          ...Array.from(ln.querySelectorAll('.sev')).map(clean),
        ].join(' '),
      );
    expect(pills(0)).toEqual(['Fixes C 3 H 16']);
    expect(pills(1)).toEqual(['Fixes C 2 H 11', 'Adds H 1']);
    expect(clean(el.querySelectorAll('.opt')[2].querySelector('.fx'))).toBe('Not scanned');
    expect(radios().map((r) => r.checked)).toEqual([true, false, false]);
    expect(document.activeElement).toBe(radios()[0]);
  });

  it('leaves the focus on a button the user already moved to', async () => {
    button('close')!.focus();
    await loaded();
    expect(document.activeElement).toBe(button('close'));
  });

  it('says so when a scanned build changes nothing critical or high', async () => {
    const none = { critical: 0, high: 0 };
    await loaded({ options: [upgradeOption({ fixes: none, adds: none })] });
    expect(text('.fx')).toBe('No critical or high changes');
  });

  it('warns that compose up reverts it, except for the same tag (AC 4)', async () => {
    await loaded({
      options: [
        upgradeOption(),
        upgradeOption({ ref: 'nginx:1.25.3', label: 'nginx:1.25.3', sameTag: true }),
      ],
    });
    expect(texts('app-banner')).toEqual([
      'Your compose file still references nginx:1.25.3; compose up will revert this upgrade.',
    ]);
    radios()[1].click();
    await settle();
    expect(texts('app-banner')).toEqual([]);
  });

  it('has no compose warning outside compose', async () => {
    await loaded({ composeProject: '' });
    expect(texts('app-banner')).toEqual([]);
  });

  it('shows the chosen image’s time limit', async () => {
    await loaded({
      options: [upgradeOption({ readyWithinSeconds: 130 }), upgradeOption({ ref: 'nginx:2' })],
    });
    expect(text('.what')).toContain('isn’t ready within 2 minutes 10 seconds, the original');
    radios()[1].click();
    await settle();
    expect(text('.what')).toBe(
      'The container is stopped and recreated with your ports, env, volumes, networks, labels and restart policy. It is offline while this runs. If the new one isn’t ready within 60 seconds, the original is restored.',
    );
  });

  it('warns about a Podman pod, with and without its name', async () => {
    await loaded({ composeProject: '', inPod: true, podName: 'blog' });
    const rest =
      'The new one will run outside it: Podman’s Docker API can’t add a container to a pod.';
    expect(text('app-banner')).toBe(`This container is in the Podman pod blog. ${rest}`);
    fixture.componentInstance.load();
    await loaded({ composeProject: '', inPod: true });
    expect(text('app-banner')).toBe(`This container is in a Podman pod. ${rest}`);
  });

  it('starts the chosen image, then closes with the upgrade', async () => {
    await loaded();
    radios()[1].click();
    await settle();
    await click('go');
    const chosen = upgradeSource().options[1];
    expect(start).toHaveBeenCalledWith(OLD_CTR, chosen.ref, chosen.imageId);
    expect(text('button.go')).toBe('Starting upgrade…');
    expect(button('close')!.getAttribute('aria-disabled')).toBe('true');
    expect(el.querySelector('fieldset')!.disabled).toBe(true);
    expect(ref.disableClose).toBe(true);
    await click('go');
    await click('close');
    expect(start).toHaveBeenCalledTimes(1);
    expect(ref.close).not.toHaveBeenCalled();
    await started({ kind: 'ok', upgrade: upgrade() });
    expect(ref.close).toHaveBeenCalledWith({ kind: 'started', upgrade: upgrade() });
    expect(ref.disableClose).toBe(false);
  });

  it('reloads the choices when the image changed, and keeps the message', async () => {
    await loaded();
    await click('go');
    await started(problem({ kind: 'image-changed' }));
    expect(options).toHaveBeenCalledTimes(2);
    const left = upgradeSource().options.slice(1);
    await loaded({ options: left });
    expect(text('[role=alert]')).toBe(
      'nginx:1.27.3 changed on this host since you opened this. Check the list and try again.',
    );
    expect(radios().map((r) => r.checked)).toEqual([true, false]);
    await click('go');
    expect(start).toHaveBeenLastCalledWith(OLD_CTR, left[0].ref, left[0].imageId);
  });

  it('shows other refusals above the buttons and can try again', async () => {
    await loaded({ composeProject: '' });
    for (const [p, message] of [
      [{ kind: 'not-running' }, '“web” is no longer running. Start it, then upgrade.'],
      [{ kind: 'busy' }, '“web” is being upgraded. Wait until it finishes.'],
      [{ kind: 'runtime-error', message: 'no space' }, 'Upgrade not started: no space'],
      [
        { kind: 'server' },
        'Something went wrong on the server. Check the logs with docker compose logs dctri, then try again.',
      ],
      [
        { kind: 'unreachable' },
        'Couldn’t reach the server. Check that the dctri container is running with docker compose ps, then try again.',
      ],
    ] as [UpgradeProblem, string][]) {
      await click('go');
      await started(problem(p));
      expect(text('[role=alert]')).toBe(message);
    }
  });

  it('closes when the container is gone or the runtime is down', async () => {
    await loaded();
    await click('go');
    await started({ kind: 'gone' });
    expect(ref.close).toHaveBeenLastCalledWith({ kind: 'gone' });
    fixture.componentInstance.load();
    loads.next({ kind: 'runtime-down' });
    expect(ref.close).toHaveBeenLastCalledWith({ kind: 'runtime-down' });
  });

  it('keeps the focus inside when the focused control goes away', async () => {
    await loaded();
    fixture.componentInstance.start(); // the focused radio is disabled now
    await settle();
    (document.activeElement as HTMLElement).blur();
    await started(problem({ kind: 'busy' }));
    expect(document.activeElement).toBe(button('go'));
    await click('go');
    await started({ kind: 'blocked', block: { code: 'swarm', detail: '' } });
    expect(document.activeElement).toBe(button('close'));
  });

  it('empty: leads to the image’s Upgrade tab', async () => {
    await loaded({ options: [] });
    expect(text('app-banner')).toBe(
      'No other nginx build on this host. Pull a newer tag first, then come back here.',
    );
    expect(text('button.close')).toBe('Close');
    expect(button('go')).toBeNull();
    await click('find');
    expect(ref.close).toHaveBeenCalledWith();
    expect(navigate).toHaveBeenCalledWith(['/images', 'c'.repeat(64), 'upgrade']);
  });

  it('empty: no link when the image is gone or its repository unknown', async () => {
    await loaded({ options: [], imageExists: false });
    expect(button('find')).toBeNull();
    fixture.componentInstance.load();
    await loaded({ options: [], repository: '' });
    expect(text('app-banner')).toBe(
      'dctri can’t tell which repository this container’s image came from.',
    );
    expect(button('find')).toBeNull();
  });

  it('blocked: when loading, and when starting', async () => {
    await loaded({ blocked: { code: 'auto_remove', detail: '' }, options: [] });
    expect(text('[role=alert]')).toBe(
      'dctri can’t upgrade this container. It was started with --rm, so stopping it would delete it and it couldn’t be restored.',
    );
    expect(text('[role=alert] code')).toBe('--rm');
    expect(texts('.actions button')).toEqual(['Close']);
    fixture.componentInstance.load();
    await loaded();
    await click('go');
    await started({ kind: 'blocked', block: { code: 'old_exists', detail: 'web-dctri-old' } });
    expect(text('[role=alert]')).toBe(
      'dctri can’t upgrade this container. “web-dctri-old” from an earlier upgrade is still here. Remove it first.',
    );
  });

  it('load error: explains and tries again', async () => {
    loads.next(problem({ kind: 'server' }));
    await settle();
    expect(text('[role=alert]')).toBe(
      'Couldn’t load the images for this container. Check the logs with docker compose logs dctri, then try again.',
    );
    expect(texts('.actions button')).toEqual(['Close', 'Try again']);
    await click('retry');
    expect(options).toHaveBeenCalledTimes(2);
    await loaded();
    expect(radios()).toHaveLength(3);
    await click('close');
    expect(ref.close).toHaveBeenCalledWith();
  });
});
