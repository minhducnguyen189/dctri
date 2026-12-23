import { ContainerRow } from '../core/containers/containers.model';
import {
  NGINX_LOG,
  OLD_CTR,
  UPGRADE_SCAN,
  rollbackFailed,
  rolledBack,
  upgrade,
  upgraded,
  upgradeSource,
} from '../core/upgrades/upgrades.fixtures';
import {
  blockedText,
  duration,
  emptyTitle,
  failureText,
  loadProblemText,
  oldRowText,
  problemText,
  progressText,
  severePills,
  upgradeAnnouncement,
  upgradeChip,
  upgradeNotice,
} from './upgrade-messages';

const oldRow = (over: Partial<ContainerRow> = {}): ContainerRow => ({
  id: OLD_CTR,
  name: 'web-dctri-old',
  image: 'nginx:1.25.3',
  imageId: 'sha256:c',
  imageExists: true,
  state: 'exited',
  status: 'Exited (0) 1 minute ago',
  ports: [],
  composeProject: 'blog',
  created: null,
  self: false,
  ...over,
});

describe('upgrade messages', () => {
  it('words every refusal', () => {
    const text = (code: string, detail = '') => blockedText({ code, detail }).join('');
    expect(text('auto_remove')).toBe(
      'It was started with --rm, so stopping it would delete it and it couldn’t be restored.',
    );
    expect(text('swarm')).toBe(
      'Docker Swarm manages it and would replace it. Update the service instead.',
    );
    expect(text('systemd')).toBe(
      'systemd manages it and would recreate it. Change the image in its unit or Quadlet file instead.',
    );
    expect(text('pod_network')).toBe(
      'It shares its network with its Podman pod, and a new container can’t join the pod.',
    );
    expect(text('shared_network', 'vpn-client')).toBe(
      '“vpn-client” uses this container’s network and would lose it.',
    );
    expect(text('old_exists', 'web-dctri-old')).toBe(
      '“web-dctri-old” from an earlier upgrade is still here. Remove it first.',
    );
    expect(text('image_missing')).toBe(
      'Its current image is no longer on this host, so dctri can’t tell your settings from the image’s.',
    );
    expect(text('something_new')).toBe('The server refused it.');
  });

  it('words every problem', () => {
    const line = (...a: Parameters<typeof problemText>) => {
      const p = problemText(...a);
      return [p.title, p.text, p.message, p.hint].filter(Boolean).join(' ');
    };
    expect(line({ kind: 'image-changed' }, 'web', 'nginx:1.27.3')).toBe(
      'nginx:1.27.3 changed on this host since you opened this. Check the list and try again.',
    );
    expect(line({ kind: 'not-running' }, 'web', '')).toBe(
      '“web” is no longer running. Start it, then upgrade.',
    );
    expect(line({ kind: 'busy' }, 'web', '')).toBe(
      '“web” is being upgraded. Wait until it finishes.',
    );
    expect(line({ kind: 'runtime-error', message: 'no space' }, 'web', '')).toBe(
      'Upgrade not started: no space',
    );
    expect(line({ kind: 'self' }, 'web', '')).toBe('This is the dctri container.');
    expect(line({ kind: 'unreachable' }, 'web', '')).toBe('Couldn’t reach the server. unreachable');
    expect(loadProblemText({ kind: 'server' }, 'web')).toEqual({
      title: 'Couldn’t load the images for this container.',
      hint: 'server',
    });
    expect(loadProblemText({ kind: 'unreachable' }, 'web').title).toBe(
      'Couldn’t reach the server.',
    );
    expect(loadProblemText({ kind: 'runtime-error', message: 'boom' }, 'web').message).toBe('boom');
  });

  it('words durations as the server does', () => {
    expect([1, 60, 61, 120, 130, 300].map(duration)).toEqual([
      '1 second',
      '60 seconds',
      '1 minute 1 second',
      '2 minutes',
      '2 minutes 10 seconds',
      '5 minutes',
    ]);
  });

  it('words the empty state, also without a repository', () => {
    expect(emptyTitle(upgradeSource())).toBe('No other nginx build on this host.');
    expect(emptyTitle(upgradeSource({ repository: '' }))).toBe(
      'dctri can’t tell which repository this container’s image came from.',
    );
  });

  it('shows only critical and high counts above zero', () => {
    expect(severePills({ critical: 3, high: 16 }).map((p) => p.text)).toEqual(['C 3', 'H 16']);
    expect(severePills({ critical: 0, high: 1 })).toEqual([
      { key: 'high', text: 'H 1', label: '1 high' },
    ]);
    expect(severePills(null)).toEqual([]);
  });

  it('numbers the steps', () => {
    const steps = ['stopping', 'creating', 'starting', 'waiting', 'finishing'] as const;
    expect(steps.map((step) => Object.values(progressText(upgrade({ step }))).join(' | '))).toEqual(
      [
        'Upgrading… step 1 of 5 | Stopping the old container',
        'Upgrading… step 2 of 5 | Creating the new container',
        'Upgrading… step 3 of 5 | Starting it',
        'Upgrading… step 4 of 5 | Waiting until it is healthy',
        'Upgrading… step 5 of 5 | Finishing',
      ],
    );
    expect(progressText(upgrade({ hasHealth: false })).detail).toBe('Checking that it stays up');
    expect(progressText(upgrade({ step: 'rolling_back' }))).toEqual({
      title: 'Rolling back…',
      detail: 'Restoring nginx:1.25.3',
    });
    expect(oldRowText(upgrade())).toBe('Kept until “web” is ready');
    expect(oldRowText(upgrade({ step: 'rolling_back' }))).toBe('Being restored as “web”');
  });

  it('announces running upgrades only', () => {
    expect(
      upgradeAnnouncement([
        upgrade(),
        upgrade({ containerName: 'db', step: 'rolling_back' }),
        upgraded({ containerName: 'cache' }),
      ]),
    ).toBe(
      'Upgrading web, step 4 of 5: Waiting until it is healthy. Rolling back db: restoring nginx:1.25.3.',
    );
    expect(upgradeAnnouncement([upgraded()])).toBe('');
  });

  it('labels results', () => {
    expect(
      [
        upgrade(),
        upgrade({ step: 'rolling_back' }),
        upgraded(),
        rolledBack(),
        rollbackFailed(),
      ].map((u) => `${upgradeChip(u).label} ${upgradeChip(u).tone}`),
    ).toEqual([
      'upgrading neutral',
      'rolling back neutral',
      'upgraded ok',
      'rolled back warn',
      'not restored bad',
    ]);
    expect(failureText(rolledBack())).toBe('The new container exited with code 1.');
    expect(
      failureText(rollbackFailed({ error: 'The new container couldn’t be started: port in use' })),
    ).toBe('The new container couldn’t be started: port in use. web couldn’t be restored.');
  });

  describe('result banner', () => {
    it('says nothing while it runs', () => {
      expect(upgradeNotice(upgrade(), '', [], 'docker')).toBeNull();
    });

    it('succeeded, with and without a scan', () => {
      expect(upgradeNotice(upgraded(), '', [], 'docker')).toEqual({
        tone: 'ok',
        title: 'web upgraded to nginx:1.27.3.',
        scan: 'Scan of the new image queued.',
        scanId: UPGRADE_SCAN,
      });
      const n = upgradeNotice(upgraded({ scanId: null, scanError: 'x' }), '', [], 'docker')!;
      expect(n.scan).toBe('The scan of the new image couldn’t be queued.');
      expect(n.scanId).toBeUndefined();
    });

    it('succeeded with the old container left', () => {
      const u = upgraded({ oldKept: true, error: 'container has dependent containers' });
      expect(upgradeNotice(u, '', [oldRow()], 'podman')).toMatchObject({
        tone: 'warn',
        title: 'web upgraded to nginx:1.27.3, but the old container couldn’t be removed.',
        oldName: 'web-dctri-old',
        message: 'container has dependent containers',
        after: 'Remove it before the next upgrade of web.',
      });
    });

    it('rolled back, with and without log lines', () => {
      expect(upgradeNotice(rolledBack(), NGINX_LOG, [], 'docker')).toEqual({
        tone: 'err',
        title: 'Upgrade failed — rolled back.',
        text: 'web is running on nginx:1.25.3 again. The new container exited with code 1. Its last log lines:',
        log: NGINX_LOG,
      });
      expect(upgradeNotice(rolledBack(), '', [], 'docker')?.text).toBe(
        'web is running on nginx:1.25.3 again. The new container exited with code 1.',
      );
    });

    it('not restored: only the commands still needed, for the engine in use', () => {
      const cmds = (u = rollbackFailed(), rows: ContainerRow[] | null = [oldRow()]) =>
        upgradeNotice(u, '', rows, 'docker')?.commands?.split('\n');
      expect(cmds()).toEqual(['docker rename web-dctri-old web', 'docker start web']);
      expect(cmds(rollbackFailed({ newContainerLeft: true }))).toEqual([
        'docker rm -f web',
        'docker rename web-dctri-old web',
        'docker start web',
      ]);
      expect(cmds(rollbackFailed(), [oldRow({ name: 'web' })])).toEqual(['docker start web']);
      expect(cmds(rollbackFailed(), [oldRow({ name: 'web', state: 'running' })])).toBeUndefined();
      expect(cmds(rollbackFailed(), null)).toHaveLength(2); // list not loaded yet
      expect(upgradeNotice(rollbackFailed(), '', [oldRow()], 'podman')?.commands).toBe(
        'podman rename web-dctri-old web\npodman start web',
      );
    });

    it('not restored because the original is gone: no commands', () => {
      const u = rollbackFailed({ rollbackError: 'the original container no longer exists' });
      const n = upgradeNotice(u, '', [], 'docker')!;
      expect(n.message).toBe('the original container no longer exists');
      expect(n.commands).toBeUndefined();
      expect(n.oldName).toBeUndefined();
    });
  });
});
