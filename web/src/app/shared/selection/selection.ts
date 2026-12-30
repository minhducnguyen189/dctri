/** The ticked rows of a table, by id. Rows that share an id are ticked together. */
export type Selection = ReadonlySet<string>;

export type HeaderState = 'none' | 'some' | 'all';

interface Row {
  id: string;
}

/** Adds id, or removes it when it's already selected. */
export function toggle(sel: Selection, id: string): Selection {
  const next = new Set(sel);
  if (!next.delete(id)) next.add(id);
  return next;
}

/** Selects every visible row, or clears them all when they already are. */
export function toggleAllVisible(sel: Selection, rows: readonly Row[]): Selection {
  const next = new Set(sel);
  const all = headerState(sel, rows) === 'all';
  for (const r of rows) {
    if (all) next.delete(r.id);
    else next.add(r.id);
  }
  return next;
}

/** The header checkbox: none, some (mixed) or all of the visible rows selected. */
export function headerState(sel: Selection, rows: readonly Row[]): HeaderState {
  if (rows.length === 0) return 'none';
  const n = rows.filter((r) => sel.has(r.id)).length;
  if (n === 0) return 'none';
  return n === rows.length ? 'all' : 'some';
}
