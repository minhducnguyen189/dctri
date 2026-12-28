import { ImageSummary } from '../core/images/images.model';
import { toRows } from './image-rows';
import { prunableImages, totalSize, unusedImages } from './unused-images';

const image = (id: string, over: Partial<ImageSummary> = {}): ImageSummary => ({
  id: `sha256:${id}`,
  tags: [],
  size: 100,
  created: '2026-01-01T00:00:00Z',
  containers: 0,
  ...over,
});

describe('unusedImages', () => {
  const unused = unusedImages(
    toRows([
      image('old'),
      image('used', { containers: 1 }),
      image('two', {
        tags: [
          { repository: 'app', tag: '1' },
          { repository: 'app', tag: '2' },
        ],
      }),
      image('digest', { digest: 'postgres@sha256:3a42', created: null }),
      image('new', { created: '2026-02-01T00:00:00Z' }),
    ]),
  );

  it('lists each image no container uses once, newest first, with its names', () => {
    expect(unused.map((i) => [i.id, i.names])).toEqual([
      ['sha256:new', []],
      ['sha256:two', ['app:1', 'app:2']],
      ['sha256:old', []],
      ['sha256:digest', ['postgres@sha256:3a42']],
    ]);
    expect(totalSize(unused)).toBe(400);
  });

  it('prunes images pulled by digest only on Docker, as the engines do', () => {
    const ids = (e: 'docker' | 'podman') => prunableImages(unused, e).map((i) => i.id);
    expect(ids('podman')).toEqual(['sha256:new', 'sha256:old']);
    expect(ids('docker')).toEqual(['sha256:new', 'sha256:old', 'sha256:digest']);
  });
});
