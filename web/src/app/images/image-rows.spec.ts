import { ImageSummary } from '../core/images/images.model';
import { filterRows, formatSize, shortId, toRows } from './image-rows';

const img = (
  id: string,
  tags: [string, string][],
  created: string | null = null,
): ImageSummary => ({
  id,
  tags: tags.map(([repository, tag]) => ({ repository, tag })),
  size: 1,
  created,
  containers: 0,
});

describe('image rows', () => {
  describe('toRows', () => {
    it('makes one row per tag, sharing the image ID (AC 2)', () => {
      const rows = toRows([
        img('sha256:a8758716bb6aa4d9', [
          ['nginx', 'latest'],
          ['nginx', '1.25.3'],
        ]),
      ]);
      expect(rows.map((r) => `${r.repository}:${r.tag}`)).toEqual(['nginx:1.25.3', 'nginx:latest']);
      expect(rows.map((r) => r.shortId)).toEqual(['a8758716bb6a', 'a8758716bb6a']);
      expect(new Set(rows.map((r) => r.key)).size).toBe(2);
    });

    it('sorts by repository, then tag naturally, with untagged images last, newest first', () => {
      const rows = toRows([
        img('sha256:old', [], '2023-01-01T00:00:00Z'),
        img('sha256:p', [['postgres', '16.1']]),
        img('sha256:unknown', []),
        img('sha256:n', [
          ['nginx', '1.10'],
          ['nginx', '1.9'],
        ]),
        img('sha256:new', [], '2024-01-01T00:00:00Z'),
        img('sha256:g', [['ghcr.io/home-assistant/home-assistant', '2024.1']]),
      ]);
      expect(rows.map((r) => (r.untagged ? r.id : `${r.repository}:${r.tag}`))).toEqual([
        'ghcr.io/home-assistant/home-assistant:2024.1',
        'nginx:1.9',
        'nginx:1.10',
        'postgres:16.1',
        'sha256:new',
        'sha256:old',
        'sha256:unknown',
      ]);
    });

    it('marks untagged images and gives them nothing to search', () => {
      const [r] = toRows([img('sha256:abc', [])]);
      expect(r).toMatchObject({
        untagged: true,
        repository: '',
        tag: '',
        haystack: '',
        key: 'sha256:abc',
      });
    });
  });

  describe('filterRows', () => {
    const rows = toRows([
      img('sha256:n', [
        ['nginx', '1.25.3'],
        ['nginx', 'latest'],
      ]),
      img('sha256:p', [['postgres', '16.1']]),
      img('sha256:d', []),
    ]);
    const refs = (q: string, untagged = false) =>
      filterRows(rows, q, untagged).map((r) =>
        r.untagged ? '<none>' : `${r.repository}:${r.tag}`,
      );

    it('hides untagged rows unless asked (AC 3)', () => {
      expect(refs('')).toEqual(['nginx:1.25.3', 'nginx:latest', 'postgres:16.1']);
      expect(refs('', true)).toEqual(['nginx:1.25.3', 'nginx:latest', 'postgres:16.1', '<none>']);
    });

    it('matches repository or tag, ignoring case, across the colon (AC 4)', () => {
      expect(refs('POSTG')).toEqual(['postgres:16.1']);
      expect(refs('latest')).toEqual(['nginx:latest']);
      expect(refs('nginx:1.25')).toEqual(['nginx:1.25.3']);
      expect(refs('redis')).toEqual([]);
      expect(refs('postg', true)).toEqual(['postgres:16.1']);
    });

    it('treats a blank query as everything', () => {
      expect(refs('   ')).toHaveLength(3);
    });
  });

  it('shortId strips sha256: and keeps 12 characters', () => {
    expect(shortId('sha256:a8758716bb6aa4d90071160d')).toBe('a8758716bb6a');
    expect(shortId('a8758716bb6aa4d90071160d')).toBe('a8758716bb6a');
  });

  it('formatSize uses decimal units and 3 significant digits like docker images', () => {
    expect(formatSize(0)).toBe('0 B');
    expect(formatSize(999)).toBe('999 B');
    expect(formatSize(1000)).toBe('1 kB');
    expect(formatSize(5_600)).toBe('5.6 kB');
    expect(formatSize(187_000_000)).toBe('187 MB');
    expect(formatSize(187_400_000)).toBe('187 MB');
    expect(formatSize(9_960_000)).toBe('9.96 MB');
    expect(formatSize(96_400_000)).toBe('96.4 MB');
    expect(formatSize(999_600)).toBe('1 MB');
    expect(formatSize(1_600_000_000)).toBe('1.6 GB');
    expect(formatSize(-1)).toBe('—');
  });
});
