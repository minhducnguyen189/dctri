import { TestBed } from '@angular/core/testing';

import { evaluation, group, succeeded } from '../core/evaluations/evaluations.fixtures';
import { typeSearch } from '../shared/table-search/testing';
import { Suggestion, SuggestionRow } from './suggest';
import { SuggestionCard } from './suggestion-card';

const MINOR = succeeded({
  id: 'e-minor',
  candidateTag: '1.25.5',
  wouldFix: group(19, { critical: 1, high: 6, medium: 10, low: 2 }),
  wouldIntroduce: group(0),
});
const MAJOR = succeeded({ id: 'e-major' });

function render(rows: SuggestionRow[], suggestion: Suggestion) {
  const f = TestBed.createComponent(SuggestionCard);
  f.componentRef.setInput('rows', rows);
  f.componentRef.setInput('suggestion', suggestion);
  f.componentRef.setInput('currentTag', '1.25.3');
  f.detectChanges();
  const el = f.nativeElement as HTMLElement;
  const text = (s: string) => el.querySelector(s)?.textContent?.replace(/\s+/g, ' ').trim();
  return { f, el, text };
}

const rows = (
  minor: SuggestionRow['evaluation'],
  major: SuggestionRow['evaluation'],
): SuggestionRow[] => [
  { candidate: { tag: '1.25.5', line: 'same-minor' }, evaluation: minor },
  { candidate: { tag: '1.27.3', line: 'same-major' }, evaluation: major },
];

describe('SuggestionCard', () => {
  it('shows the recommendation, its reason and the chipped row', () => {
    const { f, el, text } = render(rows(MINOR, MAJOR), {
      kind: 'recommended',
      tag: '1.27.3',
      reason: 'Fixes 3 CRITICAL and 16 HIGH, introduces 0 CRITICAL/HIGH.',
      stale: null,
    });
    const viewed: string[] = [];
    f.componentInstance.view.subscribe((id) => viewed.push(id));

    expect(text('.sub')).toBe('newest same-minor and same-major tags, against current 1.25.3');
    expect(text('.rec-title')).toBe('Recommended: 1.27.3');
    expect(text('.reason')).toBe('Fixes 3 CRITICAL and 16 HIGH, introduces 0 CRITICAL/HIGH.');
    expect(text('[role="status"]')).toBe('Recommended: 1.27.3');
    const trs = [...el.querySelectorAll('tbody tr')];
    expect(trs[1].classList).toContain('win');
    expect(trs[1].textContent).toContain('Recommended');
    expect(trs[0].classList).not.toContain('win');
    expect(trs.map((r) => r.querySelector('.line')?.textContent)).toEqual([
      'Same minor',
      'Same major',
    ]);
    expect(trs[0].querySelectorAll('app-severity-counts').length).toBe(2);
    const btn = trs[1].querySelector<HTMLButtonElement>('button')!;
    expect(btn.getAttribute('aria-label')).toBe('View evaluation of 1.27.3');
    btn.click();
    expect(viewed).toEqual(['e-major']);
  });

  it('shows progress while evaluating', () => {
    const running = evaluation({ id: 'e-major', status: 'running', step: 'pull' });
    const { el, text } = render(rows(MINOR, running), { kind: 'running', done: 1, total: 2 });
    expect(text('.progress')).toBe(
      'Evaluating 2 candidates… 1 of 2 done. This page can be left; evaluations keep running.',
    );
    expect(text('[role="status"]')).toBe('Evaluating 2 candidates');
    const row = el.querySelectorAll('tbody tr')[1];
    expect(row.textContent).toContain('Running');
    expect(row.textContent).toContain('Step 2 of 3 · Pulling nginx:1.27.3');
  });

  it('says no newer tag reduces vulnerabilities', () => {
    const { text } = render(rows(MINOR, MAJOR), { kind: 'none', stale: null });
    expect(text('app-banner')).toContain('No newer tag in this line reduces vulnerabilities.');
  });

  it('offers Try again on a failed row', () => {
    const failed = evaluation({
      id: 'e-major',
      status: 'failed',
      step: 'pull',
      error: { code: 'rate_limited', message: '' },
    });
    const { f, el } = render(rows(MINOR, failed), {
      kind: 'recommended',
      tag: '1.25.5',
      reason: 'x',
      stale: null,
    });
    const tags: string[] = [];
    f.componentInstance.evaluate.subscribe((t) => tags.push(t));
    const row = el.querySelectorAll('tbody tr')[1];
    expect(row.textContent).toContain('Failed');
    expect(row.textContent).toContain('Docker Hub rate limit reached (429 Too Many Requests).');
    const btn = row.querySelector<HTMLButtonElement>('button')!;
    expect(btn.textContent?.trim()).toBe('Try again');
    btn.click();
    expect(tags).toEqual(['1.27.3']);
  });

  it('shows the error banner when every candidate failed, and Evaluate for a missing one', () => {
    const failed = evaluation({ status: 'failed', error: { code: 'interrupted', message: '' } });
    const { el, text } = render(rows(failed, null), { kind: 'failed' });
    expect(text('app-banner')).toBe(
      'Couldn’t evaluate the candidates. Open a candidate to see why, or try again.',
    );
    const btn = el.querySelectorAll('tbody tr')[1].querySelector('button')!;
    expect(btn.getAttribute('aria-label')).toBe('Evaluate 1.27.3');
    expect(el.querySelectorAll('tbody tr')[1].textContent).toContain('Not evaluated');
  });

  it('says when results are stale, and emits Close', () => {
    const { f, el, text } = render(rows(MINOR, null).slice(0, 1), {
      kind: 'recommended',
      tag: '1.25.5',
      reason: 'x',
      stale: '3 d ago',
    });
    let closed = false;
    f.componentInstance.closed.subscribe(() => (closed = true));
    expect(text('.sub')).toBe('newest same-minor tag, against current 1.25.3');
    expect(text('.stale')).toBe('Results from 3 d ago. Suggest again to re-evaluate.');
    el.querySelector<HTMLButtonElement>('[aria-label="Close suggestion"]')!.click();
    expect(closed).toBe(true);
  });

  it('searches candidates by tag and line, leaving the recommendation as it is', () => {
    const { f, el, text } = render(rows(MINOR, MAJOR), {
      kind: 'recommended',
      tag: '1.27.3',
      reason: 'Fixes more.',
      stale: null,
    });
    for (const q of ['1.25', 'same minor']) {
      typeSearch(el, q);
      f.detectChanges();
      expect(el.querySelectorAll('tbody tr')).toHaveLength(1);
      expect(text('td.tag')).toBe('1.25.5');
    }
    expect(text('.rec-title')).toBe('Recommended: 1.27.3');
    expect(text('.sub')).toContain('newest same-minor and same-major tags');
  });
});
