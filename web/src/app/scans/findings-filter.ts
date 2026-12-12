import { ParamMap, Params } from '@angular/router';

import { Finding, Severity } from '../core/scans/scans.model';
import { SEVERITIES } from '../shared/severity-counts/severity-counts';

/** What the scan result table shows (story 012). Kept in the URL query. */
export interface FindingsFilter {
  severity: Severity | null; // null = all
  hasFix: boolean;
  q: string; // trimmed; '' = no search
}

export const NO_FILTER: FindingsFilter = { severity: null, hasFix: false, q: '' };

/**
 * The findings that pass f, in their given order. Search is a
 * case-insensitive substring match on the CVE ID and the package name.
 */
export function filterFindings(all: readonly Finding[], f: FindingsFilter): Finding[] {
  const q = f.q.trim().toLowerCase();
  return all.filter(
    (x) =>
      (f.severity === null || x.severity === f.severity) &&
      (!f.hasFix || x.fixedVersion !== '') &&
      (q === '' ||
        x.vulnerabilityId.toLowerCase().includes(q) ||
        x.pkgName.toLowerCase().includes(q)),
  );
}

/** Reads ?severity=high&fix=1&q=ssl; anything unknown is ignored. */
export function parseFilter(params: ParamMap): FindingsFilter {
  const sev = (params.get('severity') ?? '').toUpperCase();
  return {
    severity: SEVERITIES.find((s) => s.value === sev)?.value ?? null,
    hasFix: params.get('fix') === '1',
    q: (params.get('q') ?? '').trim(),
  };
}

/** The query params for f; a null value drops its key from the URL. */
export function filterParams(f: FindingsFilter): Params {
  return {
    severity: f.severity ? f.severity.toLowerCase() : null,
    fix: f.hasFix ? '1' : null,
    q: f.q.trim() || null,
  };
}

export function isFiltered(f: FindingsFilter): boolean {
  return f.severity !== null || f.hasFix || f.q.trim() !== '';
}

/** A stable track key: the same grouping key the server uses. */
export function findingKey(f: Finding): string {
  return `${f.severity}|${f.vulnerabilityId}|${f.pkgName}|${f.installedVersion}`;
}
