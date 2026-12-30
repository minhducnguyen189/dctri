import { Evaluation, EvaluationGroup } from '../core/evaluations/evaluations.model';
import { CompareRow } from '../core/scans/scans.model';
import { compareVerdict } from '../scans/compare-summary';
import { SEVERITIES } from '../shared/severity-counts/severity-counts';
import {
  Inline,
  Report,
  ReportTable,
  TITLES_NOTE,
  cveCell,
  dateTime,
  fixCell,
  safeFileName,
} from './report';

const versions = (v: string[]): Inline => ({ code: v.join(', ') });

/**
 * A succeeded evaluation as a report; e must have all its rows
 * (EvaluationService.getAll). Null when a compared scan was deleted.
 */
export function evaluationReport(e: Evaluation): Report | null {
  const { wouldFix: fixed, wouldIntroduce: added, stillPresent: still } = e;
  if (!fixed || !added || !still) return null;
  const [from, to] = [e.currentTag, e.candidateTag];
  const verdict = compareVerdict(
    { fixed: fixed.counts, new: added.counts, still: still.counts },
    from,
    to,
  );
  const cveTables = [
    groupTable(`Fixed in ${to}`, fixed, [`In ${from}`, 'Title'], (r) => [
      versions(r.olderVersions),
      r.title,
    ]),
    groupTable(`Added by ${to}`, added, [`In ${to}`, 'Fixed in', 'Title'], (r) => [
      versions(r.newerVersions),
      fixCell(r.fixedVersion),
      r.title,
    ]),
    groupTable('In both', still, [`In ${from}`, `In ${to}`, 'Fixed in', 'Title'], (r) => [
      versions(r.olderVersions),
      versions(r.newerVersions),
      fixCell(r.fixedVersion),
      r.title,
    ]),
  ].filter((t) => t.rows.length > 0);
  if (cveTables.length) cveTables[0].note = TITLES_NOTE;

  return {
    title: ['Upgrade ', { code: e.repository }, ' from ', { code: from }, ' to ', { code: to }],
    summary: `${verdict.headline}. ${verdict.detail}.`,
    facts: [
      { label: 'Evaluated', value: dateTime(e.finishedAt ?? e.queuedAt) },
      { label: 'Trivy database', value: databaseText(e) },
    ],
    steps: {
      heading: 'How to upgrade',
      items: [
        [
          'Replace ',
          { code: `${e.repository}:${from}` },
          ' with ',
          { code: `${e.repository}:${to}` },
          ' wherever it is used: Dockerfiles, Compose files and deployment manifests.',
        ],
        ['Check the release notes between the two versions for breaking changes.'],
        ...(added.total > 0
          ? [[`Check that the CVEs under “Added by ${to}” are acceptable.`]]
          : []),
        ['Recreate the containers, or rebuild the images based on it, and run the tests.'],
      ],
    },
    tables: [severityTable(e, fixed, added, still), ...cveTables],
    fileName: safeFileName('dctri-upgrade', e.repository, from, 'to', to),
  };
}

function databaseText(e: Evaluation): string {
  const day = (iso: string | null | undefined) => iso?.slice(0, 10) ?? 'unknown';
  const current = day(e.dbUpdatedAt?.current);
  const candidate = day(e.dbUpdatedAt?.candidate);
  return current === candidate
    ? `${current} for both scans`
    : `${current} for ${e.currentTag}, ${candidate} for ${e.candidateTag}`;
}

/** The numbers of the page's summary table. */
function severityTable(
  e: Evaluation,
  fixed: EvaluationGroup,
  added: EvaluationGroup,
  still: EvaluationGroup,
): ReportTable {
  const line = (label: string, f: number, a: number, s: number) =>
    [label, f + s, f, a, a + s].map(String);
  return {
    heading: 'CVEs by severity',
    note: '',
    columns: ['Severity', `${e.currentTag} now`, 'Fixed', 'Added', `${e.candidateTag} after`],
    rows: [
      ...SEVERITIES.filter(
        ({ key }) =>
          key !== 'unknown' || fixed.counts[key] + added.counts[key] + still.counts[key] > 0,
      ).map(({ key, label }) =>
        line(label, fixed.counts[key], added.counts[key], still.counts[key]),
      ),
      line('Total', fixed.total, added.total, still.total),
    ],
  };
}

function groupTable(
  heading: string,
  group: EvaluationGroup,
  columns: string[],
  cells: (r: CompareRow) => Inline[],
): ReportTable {
  return {
    heading: `${heading} (${group.total})`,
    note: '',
    columns: ['CVE', 'Severity', 'Package', ...columns],
    rows: group.rows.map((r) => [
      cveCell(r),
      SEVERITIES.find((s) => s.value === r.severity)?.label ?? r.severity,
      { code: r.pkgName },
      ...cells(r),
    ]),
  };
}
