/**
 * Whether a row passes a table search: a case-insensitive substring match on
 * any of its fields. A blank query matches everything.
 */
export function matchesQuery(query: string, ...fields: readonly string[]): boolean {
  const q = query.trim().toLowerCase();
  return q === '' || fields.some((f) => f.toLowerCase().includes(q));
}
