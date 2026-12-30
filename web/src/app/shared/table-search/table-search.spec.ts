import { Component, computed, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';

import { matchesQuery } from './matches-query';
import { TableSearch } from './table-search';

describe('matchesQuery', () => {
  it('matches part of any field, whatever the case and outer spaces', () => {
    expect(matchesQuery('  NGI ', 'web', 'nginx:1.25')).toBe(true);
    expect(matchesQuery('redis', 'web', 'nginx:1.25')).toBe(false);
  });

  it('does not match across two fields', () => {
    expect(matchesQuery('webng', 'web', 'nginx')).toBe(false);
  });

  it('matches everything when blank, even a row without fields', () => {
    expect(matchesQuery('  ', 'web')).toBe(true);
    expect(matchesQuery('')).toBe(true);
  });
});

@Component({
  imports: [TableSearch],
  template: `<app-table-search
    label="Search username"
    noun="user"
    [(query)]="query"
    [shown]="rows().length"
    [total]="all.length"
    [pending]="pending()"
  />`,
})
class Host {
  readonly all = ['admin', 'alice', 'bob'];
  readonly query = signal('');
  readonly pending = signal('');
  readonly rows = computed(() => this.all.filter((u) => matchesQuery(this.query(), u)));
}

describe('TableSearch', () => {
  let f: ComponentFixture<Host>;
  let el: HTMLElement;
  const input = () => el.querySelector<HTMLInputElement>('input[type=search]')!;
  const text = (sel: string) => el.querySelector(sel)?.textContent?.trim();

  beforeEach(() => {
    f = TestBed.createComponent(Host);
    el = f.nativeElement as HTMLElement;
    document.body.appendChild(el);
    f.detectChanges();
  });
  afterEach(() => el.remove());

  function type(v: string) {
    input().value = v;
    input().dispatchEvent(new Event('input'));
    f.detectChanges();
  }

  it('names the field, and shows no count or × until something is typed', () => {
    expect(input().getAttribute('aria-label')).toBe('Search username');
    expect(input().placeholder).toBe('Search username');
    expect(text('.count')).toBe('');
    expect(el.querySelector('.x')).toBeNull();
  });

  it('counts the matches in a live region', () => {
    type('al');
    expect(text('[aria-live=polite]')).toBe('1 of 3 users');
    expect(el.querySelector('.no-match')).toBeNull();
  });

  it('says when nothing matches; Clear search empties and focuses the box', () => {
    const before = input();
    type(' zed ');
    expect(input()).toBe(before);
    expect(text('.no-match .title')).toBe('No users match “zed”.');
    el.querySelector<HTMLButtonElement>('.clear')!.click();
    f.detectChanges();
    expect(input().value).toBe('');
    expect(document.activeElement).toBe(input());
    expect(el.querySelector('.no-match')).toBeNull();
  });

  it('clears with Escape and with ×', () => {
    type('al');
    input().dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    f.detectChanges();
    expect(input().value).toBe('');
    type('al');
    el.querySelector<HTMLButtonElement>('.x')!.click();
    f.detectChanges();
    expect(input().value).toBe('');
    expect(document.activeElement).toBe(input());
  });

  it('shows the pending text instead of a count or no match', () => {
    f.componentInstance.pending.set('Loading…');
    type('zed');
    expect(text('.count')).toBe('Loading…');
    expect(el.querySelector('.no-match')).toBeNull();
  });
});
