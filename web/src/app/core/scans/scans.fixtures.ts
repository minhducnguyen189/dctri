import { Finding, ScanDetail, ScanJob } from './scans.model';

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
