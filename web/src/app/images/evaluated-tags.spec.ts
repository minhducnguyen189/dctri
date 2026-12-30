import { TestBed } from '@angular/core/testing';

import { evaluation, succeeded } from '../core/evaluations/evaluations.fixtures';
import { typeSearch } from '../shared/table-search/testing';
import { EvaluatedTags } from './evaluated-tags';

describe('EvaluatedTags', () => {
  it('lists evaluations with counts, chips and View', () => {
    const f = TestBed.createComponent(EvaluatedTags);
    f.componentRef.setInput('evaluations', [
      succeeded(),
      evaluation({ id: 'e2', candidateTag: '1.27.4', status: 'running', step: 'pull' }),
      evaluation({
        id: 'e3',
        candidateTag: '1.29.0',
        status: 'failed',
        finishedAt: '2026-12-20T09:00:00.000Z',
        error: { code: 'not_found', message: '' },
      }),
    ]);
    f.componentRef.setInput('currentTag', '1.25.3');
    f.componentRef.setInput('openId', 'e2');
    f.componentRef.setInput('now', new Date('2026-12-20T10:23:40.000Z'));
    f.detectChanges();
    const el = f.nativeElement as HTMLElement;
    const viewed: string[] = [];
    f.componentInstance.view.subscribe((id) => viewed.push(id));

    expect(el.querySelector('.sub')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
      'against current 1.25.3',
    );
    const rows = [...el.querySelectorAll('tbody tr')];
    expect(rows.map((r) => r.querySelector('.tag')?.textContent)).toEqual([
      '1.27.3',
      '1.27.4',
      '1.29.0',
    ]);
    expect(rows[0].querySelectorAll('app-severity-counts').length).toBe(2);
    expect(rows[0].querySelector('.when')?.textContent).toBe('2 min ago');
    expect(rows[1].textContent).toContain('Running');
    expect(rows[1].classList).toContain('open');
    expect(rows[2].textContent).toContain('Failed');
    const view = rows[2].querySelector<HTMLButtonElement>('button')!;
    expect(view.getAttribute('aria-label')).toBe('View evaluation of 1.29.0');
    view.click();
    expect(viewed).toEqual(['e3']);
  });

  it('says when the results are gone because a compared scan was deleted', () => {
    const f = TestBed.createComponent(EvaluatedTags);
    f.componentRef.setInput('evaluations', [succeeded({ wouldFix: null, wouldIntroduce: null })]);
    f.componentRef.setInput('currentTag', '1.25.3');
    f.componentRef.setInput('openId', null);
    f.componentRef.setInput('now', new Date('2026-12-20T10:23:40.000Z'));
    f.detectChanges();
    const el = f.nativeElement as HTMLElement;
    expect(el.querySelector('tbody td.lost')?.textContent).toBe('Results no longer available');
  });

  it('searches by tag', () => {
    const f = TestBed.createComponent(EvaluatedTags);
    f.componentRef.setInput('evaluations', [
      succeeded(),
      evaluation({ id: 'e2', candidateTag: '1.29.0' }),
    ]);
    f.componentRef.setInput('currentTag', '1.25.3');
    f.componentRef.setInput('now', new Date('2026-12-20T10:23:40.000Z'));
    f.detectChanges();
    const el = f.nativeElement as HTMLElement;
    typeSearch(el, '1.29');
    f.detectChanges();
    expect([...el.querySelectorAll('td.tag')].map((td) => td.textContent)).toEqual(['1.29.0']);
  });
});
