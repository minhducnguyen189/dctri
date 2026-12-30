import { ImageRow } from './image-rows';

/** An image to delete, or one a container keeps in use. */
export interface UnusedImage {
  id: string; // full "sha256:…"
  shortId: string;
  /** Its tags, or its "repo@sha256:…" name when pulled by digest; [] = an untagged leftover. */
  names: string[];
  tagged: boolean;
  size: number;
}

/** Every unused image once, newest first, so an image goes before the one it was built on. */
export function unusedImages(rows: readonly ImageRow[]): UnusedImage[] {
  return distinctImages(rows.filter((r) => r.containers === 0));
}

/** Every image a container, running or stopped, uses. */
export function usedImages(rows: readonly ImageRow[]): UnusedImage[] {
  return distinctImages(rows.filter((r) => r.containers > 0));
}

function distinctImages(rows: readonly ImageRow[]): UnusedImage[] {
  const byId = new Map<string, UnusedImage & { time: number }>();
  for (const r of rows) {
    const name = r.untagged ? r.digest : `${r.repository}:${r.tag}`;
    const known = byId.get(r.id);
    if (known) {
      if (name) known.names.push(name);
      continue;
    }
    byId.set(r.id, {
      id: r.id,
      shortId: r.shortId,
      names: name ? [name] : [],
      tagged: !r.untagged,
      size: r.size,
      time: r.created ? Date.parse(r.created) || 0 : 0,
    });
  }
  return [...byId.values()]
    .sort((a, b) => b.time - a.time)
    .map(({ id, shortId, names, tagged, size }) => ({ id, shortId, names, tagged, size }));
}

/**
 * What the engine's prune deletes. Docker counts an image pulled only by
 * digest as untagged; Podman keeps it.
 */
export function prunableImages(
  images: readonly UnusedImage[],
  engine: 'docker' | 'podman',
): UnusedImage[] {
  return images.filter((i) => (engine === 'docker' ? !i.tagged : i.names.length === 0));
}

/** Summed sizes. Images share layers, so this is the most that can be freed. */
export function totalSize(images: readonly UnusedImage[]): number {
  return images.reduce((sum, i) => sum + i.size, 0);
}
