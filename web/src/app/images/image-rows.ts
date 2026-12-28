import { ImageSummary } from '../core/images/images.model';
import { ScanJob } from '../core/scans/scans.model';

/** One table row: a repository:tag of an image, or an untagged image. */
export interface ImageRow {
  /** Unique per row; the @for track key. */
  key: string;
  repository: string; // '' when untagged
  tag: string; // '' when untagged
  untagged: boolean;
  id: string; // full "sha256:…"
  shortId: string; // 12 hex characters
  size: number;
  created: string | null;
  containers: number;
  /** "repo@sha256:…" of an untagged image pulled by digest. */
  digest?: string;
  /** `repository:tag` lower-cased, for search; '' for untagged rows (nothing to match). */
  haystack: string;
}

const collator = new Intl.Collator('en', { numeric: true, sensitivity: 'base' });

/**
 * One row per tag (AC 2), and one row per untagged image. Tagged rows sort by
 * repository, then tag, naturally (1.9 before 1.10); untagged rows come last,
 * newest first.
 */
export function toRows(images: ImageSummary[]): ImageRow[] {
  const tagged: ImageRow[] = [];
  const untagged: ImageRow[] = [];
  for (const img of images) {
    const base = {
      id: img.id,
      shortId: shortId(img.id),
      size: img.size,
      created: img.created,
      containers: img.containers,
      ...(img.digest ? { digest: img.digest } : {}),
    };
    if (img.tags.length === 0) {
      untagged.push({
        ...base,
        key: img.id,
        repository: '',
        tag: '',
        untagged: true,
        haystack: '',
      });
      continue;
    }
    for (const t of img.tags) {
      const ref = `${t.repository}:${t.tag}`;
      tagged.push({
        ...base,
        key: `${img.id} ${ref}`,
        repository: t.repository,
        tag: t.tag,
        untagged: false,
        haystack: ref.toLowerCase(),
      });
    }
  }
  tagged.sort(
    (a, b) => collator.compare(a.repository, b.repository) || collator.compare(a.tag, b.tag),
  );
  untagged.sort((a, b) => time(b.created) - time(a.created) || a.id.localeCompare(b.id));
  return [...tagged, ...untagged];
}

/**
 * The rows to show: untagged rows only when asked (AC 3), then a
 * case-insensitive substring match on `repository:tag` (AC 4). An empty or
 * blank query matches everything.
 */
export function filterRows(rows: ImageRow[], query: string, showUntagged: boolean): ImageRow[] {
  const q = query.trim().toLowerCase();
  return rows.filter((r) => (showUntagged || !r.untagged) && (q === '' || r.haystack.includes(q)));
}

/** The Images table's order (story 013 AC 3): by name (toRows' order) or by severity. */
export type SortKey = 'name' | 'severity';

/** The ?sort= query value: 'severity', or name order for anything else. */
export function parseSort(v: string | null): SortKey {
  return v === 'severity' ? 'severity' : 'name';
}

/**
 * Rows in the chosen order. 'severity' orders by each image's last succeeded
 * scan: critical, then high, medium and low, most first; rows with no
 * succeeded scan come last. Ties keep the input (name) order. 'name' returns
 * rows as they are.
 */
export function sortRows(
  rows: ImageRow[],
  summaries: ReadonlyMap<string, ScanJob>,
  sort: SortKey,
): ImageRow[] {
  if (sort === 'name') return rows;
  const key = (r: ImageRow): number[] | null => {
    const c = summaries.get(r.id)?.counts;
    return c ? [c.critical, c.high, c.medium, c.low] : null;
  };
  return rows
    .map((row, i) => ({ row, i, k: key(row) }))
    .sort((a, b) => {
      if (!a.k || !b.k) return a.k ? -1 : b.k ? 1 : a.i - b.i;
      for (let j = 0; j < a.k.length; j++) if (a.k[j] !== b.k[j]) return b.k[j] - a.k[j];
      return a.i - b.i;
    })
    .map((x) => x.row);
}

/** The Images page's host totals (story 013 AC 4). */
export interface HostTotalsData {
  /** Distinct images on the host, untagged included. */
  images: number;
  /** Of those, how many have a succeeded scan. */
  scanned: number;
  /** Summed once per image over each image's last succeeded scan. */
  critical: number;
  high: number;
}

/**
 * Totals over every row's distinct image id, whatever the search or the
 * untagged toggle hide. Summaries for images no longer on the host are ignored.
 */
export function hostTotals(
  rows: ImageRow[],
  summaries: ReadonlyMap<string, ScanJob>,
): HostTotalsData {
  const t: HostTotalsData = { images: 0, scanned: 0, critical: 0, high: 0 };
  for (const id of new Set(rows.map((r) => r.id))) {
    t.images++;
    const c = summaries.get(id)?.counts;
    if (!c) continue;
    t.scanned++;
    t.critical += c.critical;
    t.high += c.high;
  }
  return t;
}

/** "sha256:a8758716bb6aa4d9…" → "a8758716bb6a" */
export function shortId(id: string): string {
  return id.replace(/^sha256:/, '').slice(0, 12);
}

const UNITS = ['B', 'kB', 'MB', 'GB', 'TB'];

/** Decimal units, 3 significant digits, like `docker images`: 999 B, 5.6 kB, 96.4 MB, 187 MB, 1.6 GB. */
export function formatSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '—';
  let n = bytes;
  let u = 0;
  while (n >= 1000 && u < UNITS.length - 1) {
    n /= 1000;
    u++;
  }
  if (u === 0) return `${Math.round(n)} B`;
  let r = Number(n.toPrecision(3));
  if (r >= 1000 && u < UNITS.length - 1) {
    // 999.6 kB rounds to 1000 kB: move up a unit.
    r = Number((r / 1000).toPrecision(3));
    u++;
  }
  return `${r} ${UNITS[u]}`;
}

function time(created: string | null): number {
  const t = created ? Date.parse(created) : NaN;
  return Number.isNaN(t) ? -Infinity : t;
}
