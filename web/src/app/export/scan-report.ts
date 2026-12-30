import { formatDate } from '@angular/common';

import { imageRouteId } from '../core/images/images.model';
import { Finding, ScanDetail } from '../core/scans/scans.model';
import { FindingsFilter, isFiltered } from '../scans/findings-filter';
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

const plural = (n: number, noun: string) => `${n} ${noun}${n === 1 ? '' : 's'}`;

/** "1 critical, 2 high": only the severities that occur. */
function severities(rows: readonly Finding[]): string {
  return SEVERITIES.map((s) => ({ s, n: rows.filter((r) => r.severity === s.value).length }))
    .filter(({ n }) => n > 0)
    .map(({ s, n }) => `${n} ${s.key}`)
    .join(', ');
}

/** "Critical only, with a fix, matching “ssl” (3 of 140 CVEs)", or "none, all CVEs". */
export function filterText(f: FindingsFilter, shown: number, total: number): string {
  if (!isFiltered(f)) return 'none, all CVEs';
  const q = f.q.trim();
  const parts = [
    f.severity ? `${severityLabel(f.severity)} only` : '',
    f.hasFix ? 'with a fix' : '',
    q ? `matching “${q}”` : '',
  ];
  return `${parts.filter(Boolean).join(', ')} (${shown} of ${plural(total, 'CVE')})`;
}

function severityLabel(value: string): string {
  return SEVERITIES.find((s) => s.value === value)?.label ?? value;
}

/**
 * A succeeded scan as a report. rows are the findings that pass filter, most
 * severe first; total counts all of the scan's findings.
 */
export function scanReport(
  scan: ScanDetail,
  rows: readonly Finding[],
  total: number,
  filter: FindingsFilter,
): Report {
  const shortId = imageRouteId(scan.imageId).slice(0, 12);
  const image = { code: scan.imageRef || shortId };
  const finished = scan.finishedAt ?? scan.queuedAt;
  const packages = new Set(rows.map((r) => r.pkgName)).size;
  const upgrades = packagesTable(rows);
  return {
    title: [scan.imageRef ? 'CVEs in ' : 'CVEs in image ', image],
    summary: rows.length
      ? `${plural(rows.length, 'CVE')} in ${plural(packages, 'package')}: ${severities(rows)}.`
      : 'No vulnerabilities found.',
    facts: [
      { label: 'Scanned', value: dateTime(finished) },
      {
        label: 'Trivy database',
        value: scan.dbUpdatedAt ? formatDate(scan.dbUpdatedAt, 'yyyy-MM-dd', 'en-US') : 'unknown',
      },
      { label: 'Filter', value: filterText(filter, rows.length, total) },
    ],
    steps: rows.length ? { heading: 'How to fix', items: steps(image, upgrades !== null) } : null,
    tables: rows.length
      ? [...(upgrades ? [upgrades] : []), cveTable(rows, isFiltered(filter))]
      : [],
    fileName: safeFileName(
      'dctri-scan',
      image.code,
      formatDate(finished, 'yyyyMMdd-HHmm', 'en-US'),
    ),
  };
}

function steps(image: Inline, hasFixes: boolean): Inline[][] {
  const find: Inline[] = [
    'Find where ',
    image,
    ' is built or used: a Dockerfile, a Compose file or a deployment manifest. If you don’t build this image yourself, move to a newer tag of it.',
  ];
  const rebuild = ['Rebuild the image, run the tests, and scan it again.'];
  if (!hasFixes)
    return [
      [
        'None of these CVEs has a fix yet. Look for a newer image or another base image without these packages, or scan again later.',
      ],
      find,
      rebuild,
    ];
  return [
    find,
    [
      '“Found in” shows where a package comes from. An image name with an operating system is a system package: use a newer base image, or upgrade the package in the Dockerfile. A file path is a library or a compiled program: upgrade the dependency or the toolchain in the project that builds it.',
    ],
    [
      'Choose a version that fixes every CVE of the package. Versions separated by commas belong to different release lines: stay on the current line if you can.',
    ],
    rebuild,
  ];
}

/** One row per package, installed version and location, for the CVEs with a fix. */
function packagesTable(rows: readonly Finding[]): ReportTable | null {
  const groups = new Map<string, Finding[]>();
  for (const r of rows) {
    if (!r.fixedVersion) continue;
    const key = JSON.stringify([r.pkgName, r.installedVersion, r.targets]);
    groups.set(key, [...(groups.get(key) ?? []), r]);
  }
  if (groups.size === 0) return null;
  return {
    heading: 'Packages to upgrade',
    note: '',
    columns: ['Package', 'Installed', 'Fixed in', 'CVEs fixed', 'Found in'],
    rows: [...groups.values()].map((g) => [
      { code: g[0].pkgName },
      { code: g[0].installedVersion },
      { code: [...new Set(g.map((r) => r.fixedVersion))].join('; ') },
      severities(g),
      { code: g[0].targets.join('; ') },
    ]),
  };
}

function cveTable(rows: readonly Finding[], filtered: boolean): ReportTable {
  return {
    heading: filtered ? 'Matching CVEs' : 'All CVEs',
    note: TITLES_NOTE,
    columns: ['CVE', 'Severity', 'Package', 'Installed', 'Fixed in', 'Title'],
    rows: rows.map((r) => [
      cveCell(r),
      severityLabel(r.severity),
      { code: r.pkgName },
      { code: r.installedVersion },
      fixCell(r.fixedVersion),
      r.title,
    ]),
  };
}
