import { ImageRow } from './image-rows';
import { headerState, toggle, toggleAllVisible } from '../shared/selection/selection';
import { selectedIds, taggedIds } from './image-selection';

function row(id: string, key: string, untagged = false): ImageRow {
  return {
    key,
    id,
    repository: untagged ? '' : key,
    tag: untagged ? '' : 'x',
    untagged,
    shortId: id.slice(0, 12),
    size: 1,
    created: null,
    containers: 0,
    haystack: '',
  };
}

describe('image selection', () => {
  const rows = [
    row('A', 'nginx:1'),
    row('A', 'nginx:latest'),
    row('B', 'redis:7'),
    row('C', 'c', true),
  ];

  it('toggles by image id, so rows sharing an id select together', () => {
    const sel = toggle(new Set(), 'A');
    expect(selectedIds(sel, rows)).toEqual(['A']);
    expect(rows.filter((r) => sel.has(r.id)).length).toBe(2);
    expect(toggle(sel, 'A').size).toBe(0);
  });

  it('reports the header state over the visible rows', () => {
    expect(headerState(new Set(), rows)).toBe('none');
    expect(headerState(new Set(['A']), rows)).toBe('some');
    expect(headerState(new Set(['A', 'B', 'C']), rows)).toBe('all');
    expect(headerState(new Set(['A']), [])).toBe('none');
  });

  it('selects all visible, or clears them when all are selected', () => {
    const visible = rows.slice(0, 3);
    const all = toggleAllVisible(new Set(['Z']), visible);
    expect([...all].sort()).toEqual(['A', 'B', 'Z']);
    expect([...toggleAllVisible(all, visible)]).toEqual(['Z']);
  });

  it('selectedIds drops ids no longer listed', () => {
    expect(selectedIds(new Set(['B', 'gone']), rows)).toEqual(['B']);
  });

  it('taggedIds leaves out untagged images and de-duplicates', () => {
    expect(taggedIds(rows)).toEqual(['A', 'B']);
  });
});
