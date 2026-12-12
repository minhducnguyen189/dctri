import { ImageRow } from './image-rows';

/**
 * Scan selection is a set of image ids, not row keys (story 011): rows for
 * nginx:1.25.3 and nginx:latest share one image, so ticking one ticks both
 * and "Scan selected (N)" counts the image once.
 */
export type Selection = ReadonlySet<string>;

export type HeaderState = 'none' | 'some' | 'all';

/** Adds id, or removes it when it's already selected. */
export function toggle(sel: Selection, id: string): Selection {
  const next = new Set(sel);
  if (!next.delete(id)) next.add(id);
  return next;
}

/** Selects every visible row's image, or clears them all when they already are. */
export function toggleAllVisible(sel: Selection, rows: readonly ImageRow[]): Selection {
  const next = new Set(sel);
  const all = headerState(sel, rows) === 'all';
  for (const r of rows) {
    if (all) next.delete(r.id);
    else next.add(r.id);
  }
  return next;
}

/** The header checkbox: none, some (mixed) or all of the visible rows' images selected. */
export function headerState(sel: Selection, rows: readonly ImageRow[]): HeaderState {
  if (rows.length === 0) return 'none';
  const n = rows.filter((r) => sel.has(r.id)).length;
  if (n === 0) return 'none';
  return n === rows.length ? 'all' : 'some';
}

/** The selected ids that are still in the list, in row order. */
export function selectedIds(sel: Selection, rows: readonly ImageRow[]): string[] {
  return distinctIds(rows.filter((r) => sel.has(r.id)));
}

/** Every image with at least one tag, once each: what Scan all queues. */
export function taggedIds(rows: readonly ImageRow[]): string[] {
  return distinctIds(rows.filter((r) => !r.untagged));
}

function distinctIds(rows: readonly ImageRow[]): string[] {
  return [...new Set(rows.map((r) => r.id))];
}
