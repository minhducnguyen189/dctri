/** For specs: types value into the search box whose label starts with label, under root. */
export function typeSearch(root: ParentNode, value: string, label = 'Search'): HTMLInputElement {
  const input = root.querySelector<HTMLInputElement>(`input[type=search][aria-label^="${label}"]`);
  if (!input) throw new Error(`no search box labelled "${label}…"`);
  input.value = value;
  input.dispatchEvent(new Event('input'));
  return input;
}
