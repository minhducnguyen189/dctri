import { ImageSummary } from '../core/images/images.model';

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
