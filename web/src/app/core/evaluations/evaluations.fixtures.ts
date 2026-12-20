import { CompareRow } from '../scans/scans.model';
import { Evaluation, EvaluationGroup } from './evaluations.model';

export const EVAL_ID = '01900000-0000-7000-8000-0000000000e1';
export const CURRENT_IMAGE = 'sha256:' + 'a'.repeat(64);
export const CURRENT_SCAN = '01900000-0000-7000-8000-0000000000c1';
export const CANDIDATE_SCAN = '01900000-0000-7000-8000-0000000000c2';

export function row(over: Partial<CompareRow> = {}): CompareRow {
  return {
    vulnerabilityId: 'CVE-2024-6387',
    severity: 'CRITICAL',
    pkgName: 'openssh-client',
    olderVersions: ['1:9.2p1-2+deb12u3'],
    newerVersions: [],
    fixedVersion: '1:9.2p1-2+deb12u4',
    title: 'regreSSHion: remote unauthenticated code execution in sshd',
    primaryUrl: '',
    ...over,
  };
}

export function group(
  total: number,
  counts: Partial<EvaluationGroup['counts']> = {},
  rows: CompareRow[] = [],
): EvaluationGroup {
  return {
    total,
    counts: { critical: 0, high: 0, medium: 0, low: 0, unknown: 0, ...counts },
    rows,
  };
}

/** A queued evaluation of nginx:1.25.3 → 1.27.3; override for other states. */
export function evaluation(over: Partial<Evaluation> = {}): Evaluation {
  return {
    id: EVAL_ID,
    imageId: CURRENT_IMAGE,
    repository: 'nginx',
    registry: 'Docker Hub',
    currentTag: '1.25.3',
    candidateTag: '1.27.3',
    status: 'queued',
    step: null,
    currentScanId: null,
    currentScanReused: false,
    currentScanFinishedAt: null,
    candidateScanId: null,
    failedScanId: null,
    pulledSize: 0,
    downloaded: false,
    progress: null,
    blockedBy: '',
    error: null,
    triggeredBy: 'admin',
    queuedAt: '2026-12-20T10:18:00.000Z',
    finishedAt: null,
    dbUpdatedAt: null,
    wouldFix: null,
    wouldIntroduce: null,
    stillPresent: null,
    ...over,
  };
}

/** A succeeded evaluation: 110 fixed, 2 introduced, 49 still present. */
export function succeeded(over: Partial<Evaluation> = {}): Evaluation {
  return evaluation({
    status: 'succeeded',
    currentScanId: CURRENT_SCAN,
    currentScanReused: true,
    currentScanFinishedAt: '2026-12-20T07:20:00.000Z',
    candidateScanId: CANDIDATE_SCAN,
    pulledSize: 187_000_000,
    downloaded: true,
    finishedAt: '2026-12-20T10:21:40.000Z',
    dbUpdatedAt: { current: '2026-12-19T00:00:00Z', candidate: '2026-12-19T00:00:00Z' },
    wouldFix: group(110, { critical: 3, high: 16, medium: 32, low: 59 }, [
      row(),
      row({ vulnerabilityId: 'CVE-2024-45491', pkgName: 'libexpat1' }),
    ]),
    wouldIntroduce: group(2, { medium: 1, low: 1 }, [
      row({
        vulnerabilityId: 'CVE-2026-1102',
        severity: 'MEDIUM',
        pkgName: 'libxml2',
        olderVersions: [],
        newerVersions: ['2.9.14'],
      }),
    ]),
    stillPresent: group(49, { high: 4, medium: 18, low: 27 }),
    ...over,
  });
}
