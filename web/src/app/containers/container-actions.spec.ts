import { ContainerRow, ContainerState } from '../core/containers/containers.model';
import {
  RUNNING_ONLY,
  STOP_FIRST,
  actionsFor,
  ariaLabel,
  busyLabel,
  noticeFor,
} from './container-actions';

function row(state: ContainerState, self = false): ContainerRow {
  return {
    id: 'x',
    name: 'web',
    image: 'nginx:1.25.3',
    imageId: 'sha256:a',
    imageExists: true,
    state,
    status: '',
    ports: [],
    composeProject: '',
    created: null,
    self,
  };
}

const summary = (c: ContainerRow) =>
  actionsFor(c).map((a) => (a.enabled ? a.label : `${a.label} (off: ${a.reason})`));

describe('container actions', () => {
  it('offers what each state allows (designs #19, #21)', () => {
    const off = `Remove (off: ${STOP_FIRST})`;
    const noUpgrade = `Upgrade (off: ${RUNNING_ONLY})`;
    expect(summary(row('running'))).toEqual(['Stop', 'Restart', 'Upgrade', off]);
    expect(summary(row('restarting'))).toEqual(['Stop', 'Restart', noUpgrade, off]);
    expect(summary(row('paused'))).toEqual(['Stop', noUpgrade, off]);
    expect(summary(row('exited'))).toEqual(['Start', noUpgrade, 'Remove']);
    expect(summary(row('created'))).toEqual(['Start', noUpgrade, 'Remove']);
    expect(summary(row('dead'))).toEqual(['Remove']);
    expect(summary(row('removing'))).toEqual([]);
  });

  it('offers nothing on dctri’s own container (AC 5)', () => {
    expect(actionsFor(row('running', true))).toEqual([]);
    expect(actionsFor(row('exited', true))).toEqual([]);
  });

  it('labels busy buttons', () => {
    expect(busyLabel('start')).toBe('Starting…');
    expect(busyLabel('stop')).toBe('Stopping…');
    expect(busyLabel('restart')).toBe('Restarting…');
    expect(ariaLabel('stop', 'web', false)).toBe('Stop web');
    expect(ariaLabel('stop', 'web', true)).toBe('Stopping web…');
    expect(ariaLabel('upgrade', 'web', true)).toBe('Upgrade web'); // its dialog is open
  });

  it('words each outcome', () => {
    expect(noticeFor('stop', 'web', { kind: 'ok' })).toEqual({
      tone: 'ok',
      title: 'Stopped “web”.',
    });
    expect(noticeFor('start', 'web', { kind: 'ok' })?.title).toBe('Started “web”.');
    expect(noticeFor('restart', 'web', { kind: 'ok' })?.title).toBe('Restarted “web”.');
    expect(noticeFor('remove', 'web', { kind: 'ok' })?.title).toBe('Removed “web”.');
    expect(
      noticeFor('start', 'ha', { kind: 'runtime-error', message: 'port is already allocated' }),
    ).toEqual({
      tone: 'err',
      title: 'Start “ha” failed:',
      message: 'port is already allocated',
    });
    expect(noticeFor('stop', 'web', { kind: 'not-found' })?.title).toBe('“web” no longer exists.');
    expect(noticeFor('remove', 'web', { kind: 'running' })?.title).toBe(
      'Stop “web” before removing it.',
    );
    expect(noticeFor('stop', 'web', { kind: 'upgrading' })?.title).toBe(
      '“web” is being upgraded. Wait until it finishes.',
    );
    expect(noticeFor('stop', 'dctri', { kind: 'self' })?.title).toBe(
      'This is the dctri container.',
    );
    expect(noticeFor('stop', 'web', { kind: 'failed', reason: 'server' })).toEqual({
      tone: 'err',
      title: 'Something went wrong on the server.',
      hint: 'server',
    });
    expect(noticeFor('stop', 'web', { kind: 'failed', reason: 'unreachable' })?.hint).toBe(
      'unreachable',
    );
    expect(noticeFor('stop', 'web', { kind: 'runtime-down' })).toBeNull();
  });
});
