import {
  CompareGroup,
  CompareRow,
  Finding,
  ScanComparison,
  ScanDetail,
  ScanJob,
} from './scans.model';

/** A 64-hex image id made of the digit d. */
export function hexId(d: string): string {
  return `sha256:${d.repeat(64)}`;
}

/** A scan job for tests; override what the test cares about. */
export function job(over: Partial<ScanJob> = {}): ScanJob {
  return {
    id: '0190a000-0000-7000-8000-000000000001',
    imageId: hexId('a'),
    imageRef: 'nginx:1.25.3',
    status: 'queued',
    trigger: 'user',
    triggeredBy: 'alice',
    scheduleName: null,
    queuedAt: '2026-12-12T10:14:00.000Z',
    startedAt: null,
    finishedAt: null,
    error: '',
    counts: null,
    ...over,
  };
}

/** A scan detail for tests: a succeeded job with counts and Trivy details. */
export function detail(over: Partial<ScanDetail> = {}): ScanDetail {
  return {
    ...job({
      status: 'succeeded',
      startedAt: '2026-12-07T10:14:20.000Z',
      finishedAt: '2026-12-07T10:15:02.114Z',
      counts: { critical: 1, high: 2, medium: 0, low: 1, unknown: 0 },
    }),
    trivyVersion: '0.77.0',
    dbUpdatedAt: '2026-12-06T06:12:44.000Z',
    ...over,
  };
}

/** A finding for tests; override what the test cares about. */
export function finding(over: Partial<Finding> = {}): Finding {
  return {
    vulnerabilityId: 'CVE-2024-6387',
    severity: 'CRITICAL',
    pkgName: 'openssh-client',
    installedVersion: '1:9.2p1-2',
    fixedVersion: '1:9.2p1-2+deb12u3',
    title: "openssh: regreSSHion: RCE in sshd's privsep process",
    primaryUrl: 'https://avd.aquasec.com/nvd/cve-2024-6387',
    targets: ['nginx:1.25.3 (debian 12.4)'],
    ...over,
  };
}

export const OLDER_ID = '0190a000-0000-7000-8000-00000000000a';
export const NEWER_ID = '0190a000-0000-7000-8000-00000000000b';

/** A comparison row for tests; override what the test cares about. */
export function compareRow(over: Partial<CompareRow> = {}): CompareRow {
  return {
    vulnerabilityId: 'CVE-2024-6387',
    severity: 'CRITICAL',
    pkgName: 'openssh-client',
    olderVersions: ['1:9.2p1-2'],
    newerVersions: [],
    fixedVersion: '1:9.2p1-2+deb12u3',
    title: 'regreSSHion',
    primaryUrl: 'https://avd.aquasec.com/nvd/cve-2024-6387',
    ...over,
  };
}

const NO_COUNTS = { critical: 0, high: 0, medium: 0, low: 0, unknown: 0 };

/** A group of rows with matching counts. */
export function group(rows: CompareRow[] = []): CompareGroup {
  const counts = { ...NO_COUNTS };
  for (const r of rows) counts[r.severity.toLowerCase() as keyof typeof counts]++;
  return { counts, rows };
}

/** nginx:1.25.3 → nginx:1.27.3: one fixed, one new, one still present (bumped). */
export function comparison(over: Partial<ScanComparison> = {}): ScanComparison {
  return {
    older: detail({ id: OLDER_ID, imageRef: 'nginx:1.25.3', imageId: hexId('a') }),
    newer: detail({
      id: NEWER_ID,
      imageRef: 'nginx:1.27.3',
      imageId: hexId('b'),
      finishedAt: '2026-12-08T10:20:11.000Z',
    }),
    fixed: group([compareRow()]),
    new: group([
      compareRow({
        vulnerabilityId: 'CVE-2026-1102',
        severity: 'MEDIUM',
        pkgName: 'libxml2',
        olderVersions: [],
        newerVersions: ['2.9.14'],
        fixedVersion: '',
        title: 'libxml2 overflow',
      }),
    ]),
    still: group([
      compareRow({
        vulnerabilityId: 'CVE-2024-0727',
        severity: 'HIGH',
        pkgName: 'libssl3',
        olderVersions: ['3.0.11'],
        newerVersions: ['3.0.15'],
        fixedVersion: '',
        title: 'PKCS12 crash',
      }),
    ]),
    ...over,
  };
}
