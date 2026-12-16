import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';

import { compareRow, group } from '../core/scans/scans.fixtures';
import { CompareGroup, CompareGroupKey } from '../core/scans/scans.model';
import { CompareGroupCard } from './compare-group-card';

@Component({
  imports: [CompareGroupCard],
  template: `<button
    appCompareGroup
    [key]="key()"
    [group]="group()"
    [pressed]="pressed()"
    (select)="selected.push($event)"
  ></button>`,
})
class Host {
  key = signal<CompareGroupKey>('fixed');
  group = signal<CompareGroup>(
    group([compareRow(), compareRow({ vulnerabilityId: 'CVE-2', severity: 'HIGH' })]),
  );
  pressed = signal(false);
  selected: CompareGroupKey[] = [];
}

describe('CompareGroupCard', () => {
  function render(over: { key?: CompareGroupKey; group?: CompareGroup; pressed?: boolean } = {}) {
    const fixture = TestBed.createComponent(Host);
    const host = fixture.componentInstance;
    if (over.key) host.key.set(over.key);
    if (over.group) host.group.set(over.group);
    if (over.pressed !== undefined) host.pressed.set(over.pressed);
    fixture.detectChanges();
    const button = (fixture.nativeElement as HTMLElement).querySelector('button')!;
    return { button, host };
  }
  const text = (el: Element | null) => el?.textContent?.replace(/\s+/g, ' ').trim();

  it('shows the name, meaning, total and severity pills', () => {
    const { button } = render();
    expect(button.getAttribute('type')).toBe('button');
    expect(text(button.querySelector('.name'))).toBe('Fixed');
    expect(text(button.querySelector('.sub'))).toBe('In the older scan only');
    expect(text(button.querySelector('b'))).toBe('2');
    expect(button.querySelector('app-severity-counts')).not.toBeNull();
    expect(button.getAttribute('aria-label')).toBe(
      'Fixed: 2 CVEs (1 critical, 1 high, 0 medium, 0 low, 0 unknown), in the older scan only',
    );
  });

  it('shows "None" for an empty group', () => {
    const { button } = render({ key: 'new', group: group([]) });
    expect(text(button.querySelector('.name'))).toBe('New');
    expect(text(button.querySelector('.none'))).toBe('None');
    expect(button.querySelector('b')).toBeNull();
    expect(button.querySelector('app-severity-counts')).toBeNull();
    expect(button.getAttribute('aria-label')).toBe('New: none, in the newer scan only');
  });

  it('marks the pressed card with aria-pressed and "✓ Showing"', () => {
    const off = render({ key: 'still' }).button;
    expect(off.getAttribute('aria-pressed')).toBe('false');
    expect(off.querySelector('.hint')).toBeNull();
    const on = render({ key: 'still', pressed: true }).button;
    expect(on.getAttribute('aria-pressed')).toBe('true');
    expect(on.classList).toContain('pressed');
    expect(text(on.querySelector('.hint'))).toBe('✓ Showing');
  });

  it('emits its key on click, also when empty', () => {
    const { button, host } = render({ key: 'new', group: group([]) });
    button.click();
    expect(host.selected).toEqual(['new']);
  });
});
