import {
  CONTAINER_STATES,
  ContainerRow,
  ContainerState,
} from '../core/containers/containers.model';
import {
  isLive,
  sortContainers,
  splitImageRef,
  stateTone,
  visibleContainers,
} from './container-filters';

function row(name: string, state: ContainerState, id = name): ContainerRow {
  return {
    id,
    name,
    image: 'nginx:1.25.3',
    imageId: 'sha256:a',
    imageExists: true,
    state,
    status: '',
    ports: [],
    composeProject: '',
    created: null,
    self: false,
  };
}

describe('container filters', () => {
  it('isLive matches docker ps without -a', () => {
    const live = CONTAINER_STATES.filter(isLive);
    expect(live).toEqual(['running', 'paused', 'restarting']);
  });

  it('sorts live containers first, then by name case-insensitively', () => {
    const rows = [
      row('zeta', 'exited'),
      row('Beta', 'running'),
      row('alpha', 'created'),
      row('backup', 'paused'),
      row('web10', 'running'),
      row('web9', 'running'),
    ];
    expect(sortContainers(rows).map((r) => r.name)).toEqual([
      'backup',
      'Beta',
      'web9',
      'web10',
      'alpha',
      'zeta',
    ]);
  });

  it('does not mutate its input', () => {
    const rows = [row('b', 'running'), row('a', 'running')];
    sortContainers(rows);
    expect(rows.map((r) => r.name)).toEqual(['b', 'a']);
  });

  it('visibleContainers hides stopped ones only when showStopped is off', () => {
    const rows = CONTAINER_STATES.map((s) => row(s, s));
    expect(visibleContainers(rows, true)).toHaveLength(7);
    expect(visibleContainers(rows, false).map((r) => r.state)).toEqual([
      'paused',
      'restarting',
      'running',
    ]);
  });

  it('maps every state to a chip tone', () => {
    const tones = Object.fromEntries(CONTAINER_STATES.map((s) => [s, stateTone(s)]));
    expect(tones).toEqual({
      created: 'neutral',
      running: 'ok',
      paused: 'warn',
      restarting: 'warn',
      removing: 'neutral',
      exited: 'bad',
      dead: 'bad',
    });
  });

  it('splits an image reference into registry/namespace and name', () => {
    expect(splitImageRef('nginx:1.25.3')).toEqual({ prefix: '', name: 'nginx:1.25.3' });
    expect(splitImageRef('ghcr.io/ggml-org/llama.cpp:server')).toEqual({
      prefix: 'ghcr.io/ggml-org/',
      name: 'llama.cpp:server',
    });
    expect(splitImageRef('localhost:5000/team/app:1')).toEqual({
      prefix: 'localhost:5000/team/',
      name: 'app:1',
    });
    expect(splitImageRef('quay.io/keycloak/keycloak@sha256:3f3c5f8e03c6')).toEqual({
      prefix: 'quay.io/keycloak/',
      name: 'keycloak@sha256:3f3c5f8e03c6',
    });
    expect(splitImageRef('a8758716bb6a')).toEqual({ prefix: '', name: 'a8758716bb6a' });
  });
});
