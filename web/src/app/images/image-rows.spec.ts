import { ImageSummary } from '../core/images/images.model';
import { ScanJob, SeverityCountsData } from '../core/scans/scans.model';
import { job } from '../core/scans/scans.fixtures';
import {
  filterRows,
  formatSize,
  hostTotals,
  parseSort,
  shortId,
  sortRows,
  toRows,
} from './image-rows';

const done = (imageId: string, c: number, h: number, m = 0, l = 0): [string, ScanJob] => {
  const counts: SeverityCountsData = { critical: c, high: h, medium: m, low: l, unknown: 0 };
  return [imageId, job({ imageId, status: 'succeeded', counts })];
};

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

  describe('sortRows', () => {
    const rows = toRows([
      img('sha256:a', [['alpine', '3.19']]),
      img('sha256:b', [['busybox', '1.36']]),
      img('sha256:n', [
        ['nginx', '1.25.3'],
        ['nginx', 'latest'],
      ]),
      img('sha256:p', [['postgres', '16.1']]),
      img('sha256:r', [['redis', '7.2']]),
      img('sha256:t', [['traefik', '3.0']]),
      img('sha256:z', [['zz', '1']]),
    ]);
    const names = (rs: typeof rows) => rs.map((r) => `${r.repository}:${r.tag}`);
    const sums = new Map([
      done('sha256:a', 0, 0, 1),
      done('sha256:n', 3, 18, 41, 77),
      done('sha256:p', 1, 9),
      done('sha256:r', 0, 0, 4, 12),
      done('sha256:z', 1, 9), // ties postgres: name order
    ]);

    it('orders by critical, then high, then medium and low, unscanned last in name order (AC 3)', () => {
      expect(names(sortRows(rows, sums, 'severity'))).toEqual([
        'nginx:1.25.3',
        'nginx:latest',
        'postgres:16.1',
        'zz:1',
        'redis:7.2',
        'alpine:3.19',
        'busybox:1.36',
        'traefik:3.0',
      ]);
    });

    it('ignores jobs without counts and returns name order unchanged', () => {
      const queued = new Map([['sha256:t', job({ imageId: 'sha256:t', status: 'queued' })]]);
      expect(names(sortRows(rows, queued, 'severity'))).toEqual(names(rows));
      expect(sortRows(rows, sums, 'name')).toBe(rows);
    });
  });

  describe('hostTotals', () => {
    it('counts each image once, untagged included, and sums critical and high (AC 4)', () => {
      const rows = toRows([
        img('sha256:n', [
          ['nginx', '1.25.3'],
          ['nginx', 'latest'],
        ]),
        img('sha256:p', [['postgres', '16.1']]),
        img('sha256:u', []),
        img('sha256:b', [['busybox', '1.36']]),
      ]);
      const sums = new Map([
        done('sha256:n', 3, 18),
        done('sha256:p', 1, 9),
        done('sha256:u', 0, 2),
        done('sha256:gone', 9, 9), // no longer on the host
      ]);
      expect(hostTotals(rows, sums)).toEqual({ images: 4, scanned: 3, critical: 4, high: 29 });
    });

    it('is all zeros for an empty host', () => {
      expect(hostTotals([], new Map())).toEqual({ images: 0, scanned: 0, critical: 0, high: 0 });
    });
  });

  it('parseSort accepts only severity', () => {
    expect(parseSort('severity')).toBe('severity');
    expect(parseSort(null)).toBe('name');
    expect(parseSort('size')).toBe('name');
  });
});
