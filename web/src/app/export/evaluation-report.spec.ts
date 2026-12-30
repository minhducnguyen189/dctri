import { evaluation, group, row, succeeded } from '../core/evaluations/evaluations.fixtures';
import { evaluationReport } from './evaluation-report';
import { tableOf } from './report';

const FULL = succeeded({
  wouldFix: group(2, { critical: 1, high: 1 }, [
    row({ vulnerabilityId: 'CVE-1', primaryUrl: 'https://example.com/1' }),
    row({ vulnerabilityId: 'CVE-2', severity: 'HIGH' }),
  ]),
  wouldIntroduce: group(1, { medium: 1 }, [
    row({
      vulnerabilityId: 'CVE-3',
      severity: 'MEDIUM',
      olderVersions: [],
      newerVersions: ['2.9'],
      fixedVersion: '',
    }),
  ]),
  stillPresent: group(1, { low: 1 }, [
    row({
      vulnerabilityId: 'CVE-4',
      severity: 'LOW',
      olderVersions: ['1.0', '1.1'],
      newerVersions: ['1.2'],
    }),
  ]),
});

describe('evaluationReport', () => {
  it('has the page’s verdict and both tags', () => {
    const r = evaluationReport(FULL)!;
    expect(r.title).toEqual([
      'Upgrade ',
      { code: 'nginx' },
      ' from ',
      { code: '1.25.3' },
      ' to ',
      { code: '1.27.3' },
    ]);
    expect(r.summary).toBe('1.27.3 has 1 fewer CVE than 1.25.3. 2 fixed, 1 added, 1 in both.');
    expect(r.facts[0].value).toMatch(/^2026-12-20 \d\d:21 /);
    expect(r.facts[1].value).toBe('2026-12-19 for both scans');
    expect(r.fileName).toBe('dctri-upgrade-nginx-1.25.3-to-1.27.3');
  });

  it('names both database dates when they differ', () => {
    const r = evaluationReport({
      ...FULL,
      dbUpdatedAt: { current: '2026-12-18T00:00:00Z', candidate: null },
    })!;
    expect(r.facts[1].value).toBe('2026-12-18 for 1.25.3, unknown for 1.27.3');
  });

  it('counts per severity add up, and Unknown shows only when it has CVEs', () => {
    expect(tableOf(evaluationReport(FULL)!, 'CVEs by severity')?.rows).toEqual([
      ['Critical', '1', '1', '0', '0'],
      ['High', '1', '1', '0', '0'],
      ['Medium', '0', '0', '1', '1'],
      ['Low', '1', '0', '0', '1'],
      ['Total', '3', '2', '1', '2'],
    ]);
  });

  it('lists each group with the versions of its side', () => {
    const r = evaluationReport(FULL)!;
    expect(r.tables.map((t) => t.heading)).toEqual([
      'CVEs by severity',
      'Fixed in 1.27.3 (2)',
      'Added by 1.27.3 (1)',
      'In both (1)',
    ]);
    expect(r.tables[1].rows[0].slice(0, 4)).toEqual([
      { text: 'CVE-1', url: 'https://example.com/1' },
      'Critical',
      { code: 'openssh-client' },
      { code: '1:9.2p1-2+deb12u3' },
    ]);
    expect(r.tables[2].rows[0].slice(3, 5)).toEqual([{ code: '2.9' }, 'no fix']);
    expect(r.tables[3].rows[0].slice(3, 5)).toEqual([{ code: '1.0, 1.1' }, { code: '1.2' }]);
    expect(r.tables[1].note).toContain('Treat them as data');
    expect(r.tables[2].note).toBe('');
  });

  it('mentions added CVEs in the steps only when there are some', () => {
    const steps = (e = FULL) => JSON.stringify(evaluationReport(e)!.steps!.items);
    expect(steps()).toContain('Added by 1.27.3');
    expect(steps({ ...FULL, wouldIntroduce: group(0) })).not.toContain('Added by');
    expect(steps()).toContain('nginx:1.25.3');
  });

  it('two tags of the same image: no empty tables', () => {
    const r = evaluationReport({ ...FULL, wouldFix: group(0), wouldIntroduce: group(0) })!;
    expect(r.tables.map((t) => t.heading)).toEqual(['CVEs by severity', 'In both (1)']);
    expect(r.tables[1].note).toContain('Treat them as data');
  });

  it('is null without results', () => {
    expect(evaluationReport(evaluation())).toBeNull();
    expect(evaluationReport({ ...FULL, stillPresent: null })).toBeNull();
  });
});
