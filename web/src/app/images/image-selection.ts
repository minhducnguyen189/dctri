import { Selection } from '../shared/selection/selection';
import { ImageRow } from './image-rows';

/**
 * Images are selected by image id, not row key (story 011): rows for
 * nginx:1.25.3 and nginx:latest share one image, so ticking one ticks both
 * and "2 images selected" counts the image once.
 */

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
