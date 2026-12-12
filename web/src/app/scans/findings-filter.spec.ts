import { convertToParamMap } from '@angular/router';

import { finding } from '../core/scans/scans.fixtures';
import {
  NO_FILTER,
  filterFindings,
  filterParams,
  findingKey,
  isFiltered,
  parseFilter,
} from './findings-filter';

describe('findings-filter', () => {
  const all = [
    finding({ vulnerabilityId: 'CVE-2024-6387', severity: 'CRITICAL', pkgName: 'openssh-client' }),
    finding({
      vulnerabilityId: 'CVE-2024-5535',
      severity: 'HIGH',
      pkgName: 'libssl3',
      fixedVersion: '',
    }),
    finding({ vulnerabilityId: 'CVE-2023-4911', severity: 'HIGH', pkgName: 'libc6' }),
    finding({ vulnerabilityId: 'GHSA-xxxx', severity: 'LOW', pkgName: 'zlib1g', fixedVersion: '' }),
  ];
  const ids = (xs: { vulnerabilityId: string }[]) => xs.map((x) => x.vulnerabilityId);

  it('returns everything with no filter', () => {
    expect(filterFindings(all, NO_FILTER)).toEqual(all);
  });

  it('filters by severity only', () => {
    expect(ids(filterFindings(all, { ...NO_FILTER, severity: 'HIGH' }))).toEqual([
      'CVE-2024-5535',
      'CVE-2023-4911',
    ]);
  });

  it('filters by has fix only', () => {
    expect(ids(filterFindings(all, { ...NO_FILTER, hasFix: true }))).toEqual([
      'CVE-2024-6387',
      'CVE-2023-4911',
    ]);
  });

  it('searches the CVE ID case-insensitively', () => {
    expect(ids(filterFindings(all, { ...NO_FILTER, q: 'cve-2024' }))).toEqual([
      'CVE-2024-6387',
      'CVE-2024-5535',
    ]);
  });

  it('searches the package name', () => {
    expect(ids(filterFindings(all, { ...NO_FILTER, q: ' SSL ' }))).toEqual(['CVE-2024-5535']);
  });

  it('combines all three', () => {
    expect(ids(filterFindings(all, { severity: 'HIGH', hasFix: true, q: 'lib' }))).toEqual([
      'CVE-2023-4911',
    ]);
  });

  it('can return nothing', () => {
    expect(filterFindings(all, { severity: 'MEDIUM', hasFix: false, q: '' })).toEqual([]);
  });

  it('parses the query and ignores unknown values', () => {
    expect(parseFilter(convertToParamMap({ severity: 'high', fix: '1', q: ' ssl ' }))).toEqual({
      severity: 'HIGH',
      hasFix: true,
      q: 'ssl',
    });
    expect(parseFilter(convertToParamMap({ severity: 'bogus', fix: 'yes' }))).toEqual(NO_FILTER);
    expect(parseFilter(convertToParamMap({}))).toEqual(NO_FILTER);
  });

  it('round-trips through query params', () => {
    const f = { severity: 'LOW' as const, hasFix: true, q: 'zlib' };
    expect(filterParams(f)).toEqual({ severity: 'low', fix: '1', q: 'zlib' });
    expect(parseFilter(convertToParamMap(filterParams(f)))).toEqual(f);
    expect(filterParams(NO_FILTER)).toEqual({ severity: null, fix: null, q: null });
  });

  it('knows when a filter is set', () => {
    expect(isFiltered(NO_FILTER)).toBe(false);
    expect(isFiltered({ ...NO_FILTER, q: 'x' })).toBe(true);
  });

  it('builds a stable key', () => {
    expect(findingKey(all[0])).toBe('CRITICAL|CVE-2024-6387|openssh-client|1:9.2p1-2');
  });
});
