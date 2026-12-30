import { TestBed } from '@angular/core/testing';

import { CompareGroupKey } from '../core/scans/scans.model';
import { CompareGroupTabs } from './compare-group-tabs';

describe('CompareGroupTabs', () => {
  it('shows each group with its size, marks the selected one and emits the clicked one', () => {
    const f = TestBed.createComponent(CompareGroupTabs);
    f.componentRef.setInput('labels', { fixed: 'Fixed in 2', new: 'Added by 2', still: 'In both' });
    f.componentRef.setInput('totals', { fixed: 98, new: 0, still: 63 });
    f.componentRef.setInput('selected', 'fixed');
    const got: CompareGroupKey[] = [];
    f.componentInstance.select.subscribe((k) => got.push(k));
    f.detectChanges();
    const buttons = [
      ...(f.nativeElement as HTMLElement).querySelectorAll<HTMLButtonElement>('button'),
    ];
    expect(buttons.map((b) => b.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
      'Fixed in 2 98',
      'Added by 2 0',
      'In both 63',
    ]);
    expect(buttons.map((b) => b.getAttribute('aria-pressed'))).toEqual(['true', 'false', 'false']);
    buttons[1].click();
    expect(got).toEqual(['new']);
  });
});
