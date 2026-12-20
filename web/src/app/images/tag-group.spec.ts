import { TestBed } from '@angular/core/testing';

import { EVALUATE_LATER, TagGroup } from './tag-group';

describe('TagGroup', () => {
  function render(tags: string[], extra: Record<string, unknown> = {}) {
    const f = TestBed.createComponent(TagGroup);
    f.componentRef.setInput('heading', 'Same major');
    f.componentRef.setInput('subtitle', '1.x');
    f.componentRef.setInput('tags', tags);
    for (const [k, v] of Object.entries(extra)) f.componentRef.setInput(k, v);
    f.detectChanges();
    return f;
  }
  const rows = (el: HTMLElement) =>
    [...el.querySelectorAll('tbody td.tag')].map((td) => td.textContent?.trim());

  it('shows heading, subtitle, count and a row per tag', () => {
    const el = render(['1.27.3', '1.26.0']).nativeElement as HTMLElement;
    expect(el.querySelector('h2')?.textContent).toBe('Same major');
    expect(el.querySelector('.sub')?.textContent).toBe('1.x');
    expect(el.querySelector('.count')?.textContent?.trim()).toBe('2');
    expect(el.querySelector('.count')?.getAttribute('aria-label')).toBe('2 tags');
    expect(rows(el)).toEqual(['1.27.3', '1.26.0']);
    expect(el.querySelector('table')?.getAttribute('aria-labelledby')).toBe(
      el.querySelector('h2')?.id,
    );
  });

  it('caps at 10 rows until Show N more', () => {
    const tags = Array.from({ length: 13 }, (_, i) => `1.${20 - i}.0`);
    const f = render(tags);
    const el = f.nativeElement as HTMLElement;
    expect(rows(el)).toHaveLength(10);
    const more = el.querySelector<HTMLButtonElement>('.more button')!;
    expect(more.textContent?.trim()).toBe('Show 3 more');
    more.click();
    f.detectChanges();
    expect(rows(el)).toHaveLength(13);
    expect(el.querySelector('.more')).toBeNull();
  });

  it('adds at most 200 rows per click on a long list', () => {
    const tags = Array.from({ length: 450 }, (_, i) => `t${i}`);
    const f = render(tags);
    const el = f.nativeElement as HTMLElement;
    const more = () => el.querySelector<HTMLButtonElement>('.more button');
    expect(more()?.textContent?.trim()).toBe('Show 200 more');
    more()!.click();
    f.detectChanges();
    expect(rows(el)).toHaveLength(210);
    expect(more()?.textContent?.trim()).toBe('Show 200 more');
    more()!.click();
    f.detectChanges();
    expect(more()?.textContent?.trim()).toBe('Show 40 more');
    more()!.click();
    f.detectChanges();
    expect(rows(el)).toHaveLength(450);
    expect(more()).toBeNull();
  });

  it('shows the empty text instead of a table', () => {
    const el = render([], { emptyText: 'No newer major version.' }).nativeElement as HTMLElement;
    expect(el.querySelector('table')).toBeNull();
    expect(el.querySelector('.none')?.textContent).toBe('No newer major version.');
    expect(el.querySelector('.count')?.getAttribute('aria-label')).toBe('0 tags');
  });

  it('keeps Evaluate focusable but disabled, with a title, until story 017', () => {
    const f = render(['1.25.5']);
    const emitted: string[] = [];
    f.componentInstance.evaluate.subscribe((t) => emitted.push(t));
    const btn = (f.nativeElement as HTMLElement).querySelector<HTMLButtonElement>('td.act button')!;
    expect(btn.disabled).toBe(false);
    expect(btn.getAttribute('aria-disabled')).toBe('true');
    expect(btn.title).toBe(EVALUATE_LATER);
    expect(btn.getAttribute('aria-label')).toBe('Evaluate 1.25.5');
    btn.click();
    expect(emitted).toEqual([]);
  });

  it('emits the tag once evaluation is enabled', () => {
    const f = render(['1.25.5'], { evaluateEnabled: true });
    const emitted: string[] = [];
    f.componentInstance.evaluate.subscribe((t) => emitted.push(t));
    const btn = (f.nativeElement as HTMLElement).querySelector<HTMLButtonElement>('td.act button')!;
    expect(btn.getAttribute('aria-disabled')).toBeNull();
    btn.click();
    expect(emitted).toEqual(['1.25.5']);
  });
});
