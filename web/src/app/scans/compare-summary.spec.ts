import { TestBed } from '@angular/core/testing';

import { SeverityCountsData } from '../core/scans/scans.model';
import { CompareCounts, CompareSummary, compareVerdict } from './compare-summary';

const n = (critical = 0, high = 0, medium = 0, low = 0, unknown = 0): SeverityCountsData => ({
  critical,
  high,
  medium,
  low,
  unknown,
});
const counts = (fixed = n(), added = n(), still = n()): CompareCounts => ({
  fixed,
  new: added,
  still,
});
const KEYCLOAK = counts(n(1, 23, 63, 11), n(), n(0, 1, 30, 32));

describe('compareVerdict', () => {
  const verdict = (c: CompareCounts) => compareVerdict(c, '26.8', 'latest');

  it('says how many fewer CVEs there are', () => {
    expect(verdict(KEYCLOAK)).toEqual({
      tone: 'good',
      headline: 'latest has 98 fewer CVEs than 26.8',
      detail: '98 fixed, none added, 63 in both',
    });
  });

  it('warns about new critical and high CVEs even when the total drops', () => {
    expect(verdict(counts(n(0, 0, 9), n(1, 2), n(0, 0, 1)))).toEqual({
      tone: 'warn',
      headline: 'latest has 6 fewer CVEs than 26.8',
      detail: '9 fixed, 3 added (1 critical, 2 high), 1 in both',
    });
  });

  it('warns when there are more CVEs', () => {
    expect(verdict(counts(n(), n(0, 0, 1)))).toMatchObject({
      tone: 'warn',
      headline: 'latest has 1 more CVE than 26.8',
    });
  });

  it('tells the same CVEs from as many different ones', () => {
    expect(verdict(counts(n(), n(), n(0, 1)))).toMatchObject({
      tone: 'same',
      headline: 'latest has the same 1 CVE as 26.8',
    });
    expect(verdict(counts(n(0, 0, 1), n(0, 0, 0, 1)))).toMatchObject({
      tone: 'same',
      headline: 'latest has as many CVEs as 26.8, but not the same ones',
    });
  });

  it('says when a side has no CVEs', () => {
    expect(verdict(counts(n(2)))).toMatchObject({
      tone: 'good',
      headline: 'latest has no CVEs; 26.8 has 2',
    });
    expect(compareVerdict(counts(), 'the older scan', 'the newer scan', true).headline).toBe(
      'The newer scan has no CVEs, and neither does the older scan',
    );
  });
});

describe('CompareSummary', () => {
  function rows(c: CompareCounts) {
    const f = TestBed.createComponent(CompareSummary);
    f.componentRef.setInput('counts', c);
    f.componentRef.setInput('from', '26.8');
    f.componentRef.setInput('to', 'latest');
    f.detectChanges();
    return [...(f.nativeElement as HTMLElement).querySelectorAll('tbody tr')].map((tr) =>
      [...tr.children].map((td) => td.textContent?.trim()),
    );
  }

  it('shows before, fixed, added and after per severity, with a total', () => {
    expect(rows(KEYCLOAK)).toEqual([
      ['Critical', '1', '−1', '0', '0'],
      ['High', '24', '−23', '0', '1'],
      ['Medium', '93', '−63', '0', '30'],
      ['Low', '43', '−11', '0', '32'],
      ['Total', '161', '−98', '0', '63'],
    ]);
  });

  it('shows Unknown only when it has CVEs', () => {
    expect(rows(counts(n(), n(0, 0, 0, 0, 2)))[4]).toEqual(['Unknown', '0', '0', '+2', '2']);
  });
});
