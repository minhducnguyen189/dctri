import { TestBed } from '@angular/core/testing';

import { pullJob } from '../core/pulls/pulls.fixtures';
import { TagGroup } from './tag-group';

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

  it('emits the tag from Evaluate', () => {
    const f = render(['1.25.5']);
    const emitted: string[] = [];
    f.componentInstance.evaluate.subscribe((t) => emitted.push(t));
    const btn = (f.nativeElement as HTMLElement).querySelector<HTMLButtonElement>(
      'td.act button:not(.pull)',
    )!;
    expect(btn.getAttribute('aria-disabled')).toBeNull();
    expect(btn.getAttribute('aria-label')).toBe('Evaluate 1.25.5');
    btn.click();
    expect(emitted).toEqual(['1.25.5']);
  });

  it('shows the summary of an evaluated tag with View', () => {
    const f = render(['1.27.3', '1.26.0'], {
      evaluated: new Map([['1.27.3', { id: 'e1', summary: 'fixes 110 · adds 2' }]]),
    });
    const el = f.nativeElement as HTMLElement;
    const viewed: string[] = [];
    f.componentInstance.view.subscribe((id) => viewed.push(id));
    const first = el.querySelectorAll('tbody tr')[0];
    expect(first.querySelector('.done')?.textContent).toBe('fixes 110 · adds 2');
    const btns = [...first.querySelectorAll<HTMLButtonElement>('td.act button:not(.pull)')];
    expect(btns.map((b) => b.textContent?.trim())).toEqual(['View']);
    expect(btns[0].getAttribute('aria-label')).toBe('View evaluation of 1.27.3');
    btns[0].click();
    expect(viewed).toEqual(['e1']);
    expect(el.querySelectorAll('tbody tr')[1].querySelector('.done')).toBeNull();
  });

  it('has Pull on every row, which emits the tag (story 020)', () => {
    const f = render(['1.27.3', '1.26.0']);
    const pulled: string[] = [];
    f.componentInstance.pull.subscribe((t) => pulled.push(t));
    const btns = [
      ...(f.nativeElement as HTMLElement).querySelectorAll<HTMLButtonElement>('td.act button.pull'),
    ];
    expect(btns.map((b) => b.getAttribute('aria-label'))).toEqual(['Pull 1.27.3', 'Pull 1.26.0']);
    btns[1].click();
    expect(pulled).toEqual(['1.26.0']);
  });

  it('shows each tag’s newest pull as a chip that reopens it, and disables Pull while it runs', () => {
    const running = pullJob({ tag: '1.27.3' });
    const failed = pullJob({ id: 'p2', tag: '1.26.0', ref: 'nginx:1.26.0', status: 'failed' });
    const f = render(['1.27.3', '1.26.0', '1.25.5'], {
      pulls: new Map([
        ['1.27.3', running],
        ['1.26.0', failed],
      ]),
    });
    const el = f.nativeElement as HTMLElement;
    const shown: string[] = [];
    const pulledTags: string[] = [];
    f.componentInstance.showPull.subscribe((j) => shown.push(j.id));
    f.componentInstance.pull.subscribe((t) => pulledTags.push(t));
    const rowsEl = el.querySelectorAll('tbody tr');

    const chip0 = rowsEl[0].querySelector<HTMLButtonElement>('td.pst button')!;
    expect(chip0.textContent?.trim()).toBe('Pulling 60%');
    expect(chip0.getAttribute('aria-label')).toBe('Pulling 60% 1.27.3: show pull');
    expect(rowsEl[0].querySelector('app-status-chip')?.classList).toContain('run');
    const pull0 = rowsEl[0].querySelector<HTMLButtonElement>('button.pull')!;
    expect(pull0.getAttribute('aria-disabled')).toBe('true');
    pull0.click();
    expect(pulledTags).toEqual([]);
    chip0.click();
    expect(shown).toEqual([running.id]);

    expect(rowsEl[1].querySelector('td.pst')?.textContent?.trim()).toBe('Pull failed');
    expect(rowsEl[1].querySelector('button.pull')?.getAttribute('aria-disabled')).not.toBe('true');
    expect(rowsEl[2].querySelector('td.pst button')).toBeNull();
  });
});
