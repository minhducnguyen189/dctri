import { evaluation, group, succeeded } from '../core/evaluations/evaluations.fixtures';
import { Evaluation } from '../core/evaluations/evaluations.model';
import { NGINX_TAGS } from '../core/registry/registry.fixtures';
import { TagList } from '../core/registry/registry.model';
import {
  SuggestionRow,
  pickCandidates,
  rankCandidates,
  reasonLine,
  reusable,
  suggestDisabledReason,
  suggestDisabledText,
} from './suggest';

const NOW = new Date('2026-12-20T12:00:00.000Z');
const tags = (over: Partial<TagList>): TagList => ({ ...NGINX_TAGS, ...over });

function result(
  tag: string,
  fix: Partial<Record<'critical' | 'high' | 'medium' | 'low' | 'unknown', number>>,
  intro: Partial<Record<'critical' | 'high' | 'medium' | 'low' | 'unknown', number>> = {},
  over: Partial<Evaluation> = {},
): Evaluation {
  const sum = (c: object) => Object.values(c).reduce((a: number, b: number) => a + b, 0);
  return succeeded({
    id: 'e-' + tag,
    candidateTag: tag,
    finishedAt: '2026-12-20T11:00:00.000Z',
    wouldFix: group(sum(fix), fix),
    wouldIntroduce: group(sum(intro), intro),
    ...over,
  });
}

const minor = (e: Evaluation | null): SuggestionRow => ({
  candidate: { tag: '1.25.5', line: 'same-minor' },
  evaluation: e,
});
const major = (e: Evaluation | null): SuggestionRow => ({
  candidate: { tag: '1.27.3', line: 'same-major' },
  evaluation: e,
});

describe('pickCandidates', () => {
  it('takes the newest same-minor and same-major tags', () => {
    expect(pickCandidates(NGINX_TAGS)).toEqual([
      { tag: '1.25.5', line: 'same-minor' },
      { tag: '1.27.3', line: 'same-major' },
    ]);
  });
  it('leaves out empty groups', () => {
    expect(pickCandidates(tags({ sameMinor: [] }))).toEqual([
      { tag: '1.27.3', line: 'same-major' },
    ]);
    expect(pickCandidates(tags({ sameMajor: [] }))).toEqual([
      { tag: '1.25.5', line: 'same-minor' },
    ]);
  });
  it('never picks a newer major', () => {
    expect(pickCandidates(tags({ sameMinor: [], sameMajor: [], newerMajor: ['2.0.0'] }))).toEqual(
      [],
    );
  });
  it('picks nothing for a non-version tag', () => {
    expect(pickCandidates(tags({ versioned: false, current: 'latest' }))).toEqual([]);
  });
  it('deduplicates by tag', () => {
    expect(pickCandidates(tags({ sameMinor: ['1.25.5'], sameMajor: ['1.25.5'] }))).toEqual([
      { tag: '1.25.5', line: 'same-minor' },
    ]);
  });
});

describe('suggestDisabledReason', () => {
  it('is null when there are candidates', () => {
    expect(suggestDisabledReason(NGINX_TAGS)).toBeNull();
  });
  it('explains each case', () => {
    const notVersion = suggestDisabledReason(tags({ versioned: false, current: 'latest' }))!;
    expect(suggestDisabledText(notVersion)).toBe(
      'latest isn’t a version number. Pick a tag below to evaluate.',
    );
    const majorOnly = suggestDisabledReason(
      tags({ sameMinor: [], sameMajor: [], newerMajor: ['2.0.0'] }),
    )!;
    expect(suggestDisabledText(majorOnly)).toBe(
      'Only newer major versions exist, and they aren’t suggested. Evaluate one manually.',
    );
    const upToDate = suggestDisabledReason(tags({ sameMinor: [], sameMajor: [] }))!;
    expect(suggestDisabledText(upToDate)).toBe(
      '1.25.3 is already the newest version. Pick another tag below to evaluate.',
    );
  });
});

describe('reusable', () => {
  it('reuses active and fresh succeeded evaluations only', () => {
    expect(reusable(evaluation(), NOW)).toBe(true);
    expect(reusable(evaluation({ status: 'running', step: 'pull' }), NOW)).toBe(true);
    expect(reusable(succeeded({ finishedAt: '2026-12-19T13:00:00.000Z' }), NOW)).toBe(true);
    expect(reusable(succeeded({ finishedAt: '2026-12-19T11:00:00.000Z' }), NOW)).toBe(false);
    expect(reusable(evaluation({ status: 'failed' }), NOW)).toBe(false);
    expect(reusable(null, NOW)).toBe(false);
  });
});

describe('rankCandidates', () => {
  it('recommends the candidate fixing the most CRITICAL+HIGH', () => {
    const s = rankCandidates(
      [
        minor(result('1.25.5', { critical: 1, high: 6, medium: 10 })),
        major(result('1.27.3', { critical: 3, high: 16 }, { medium: 1 })),
      ],
      NOW,
    );
    expect(s).toEqual({
      kind: 'recommended',
      tag: '1.27.3',
      reason: 'Fixes 3 CRITICAL and 16 HIGH, introduces 0 CRITICAL/HIGH.',
      stale: null,
    });
  });

  it('breaks a tie by fewer CRITICAL+HIGH introduced', () => {
    const s = rankCandidates(
      [minor(result('1.25.5', { high: 2 }, { high: 1 })), major(result('1.27.3', { high: 2 }))],
      NOW,
    );
    expect(s).toMatchObject({
      tag: '1.27.3',
      reason:
        'Fixes 2 HIGH, introduces 0 CRITICAL/HIGH. 1.25.5 fixes as many but introduces more CRITICAL/HIGH.',
    });
  });

  it('breaks a full tie by the smaller jump', () => {
    const s = rankCandidates(
      [
        minor(result('1.25.5', { high: 2, low: 1 })),
        major(result('1.27.3', { high: 2, medium: 5 })),
      ],
      NOW,
    );
    expect(s).toMatchObject({
      tag: '1.25.5',
      reason:
        'Fixes 2 HIGH, introduces 0 CRITICAL/HIGH. 1.27.3 fixes as many; 1.25.5 is the smaller jump.',
    });
  });

  it('recommends a candidate fixing only MEDIUM/LOW', () => {
    expect(rankCandidates([minor(result('1.25.5', { medium: 4, low: 2 }))], NOW)).toMatchObject({
      tag: '1.25.5',
      reason: 'Fixes 4 MEDIUM and 2 LOW, introduces 0 CRITICAL/HIGH.',
    });
  });

  it('skips a candidate that introduces more CRITICAL+HIGH than it fixes', () => {
    expect(
      rankCandidates([minor(result('1.25.5', { high: 1, medium: 9 }, { critical: 2 }))], NOW),
    ).toEqual({ kind: 'none', stale: null });
  });

  it('says none when no candidate fixes anything', () => {
    expect(
      rankCandidates([minor(result('1.25.5', {})), major(result('1.27.3', {}, { low: 1 }))], NOW),
    ).toEqual({
      kind: 'none',
      stale: null,
    });
  });

  it('ranks the succeeded ones when another failed', () => {
    const failed = evaluation({
      candidateTag: '1.27.3',
      status: 'failed',
      error: { code: 'rate_limited', message: '' },
    });
    expect(
      rankCandidates([minor(result('1.25.5', { critical: 1, high: 6 })), major(failed)], NOW),
    ).toMatchObject({
      tag: '1.25.5',
      reason:
        'Fixes 1 CRITICAL and 6 HIGH, introduces 0 CRITICAL/HIGH. 1.27.3 couldn’t be evaluated.',
    });
  });

  it('is failed when no row has results', () => {
    const failed = evaluation({ status: 'failed' });
    const lost = succeeded({ wouldFix: null, wouldIntroduce: null });
    expect(rankCandidates([minor(failed), major(lost)], NOW)).toEqual({ kind: 'failed' });
    expect(rankCandidates([minor(null)], NOW)).toEqual({ kind: 'failed' });
  });

  it('is running while any candidate is active', () => {
    expect(
      rankCandidates(
        [
          minor(result('1.25.5', { high: 1 })),
          major(evaluation({ status: 'running', step: 'pull' })),
        ],
        NOW,
      ),
    ).toEqual({ kind: 'running', done: 1, total: 2 });
  });

  it('flags results older than 24 h', () => {
    const old = result('1.25.5', { high: 1 }, {}, { finishedAt: '2026-12-17T12:00:00.000Z' });
    expect(rankCandidates([minor(old)], NOW)).toMatchObject({
      kind: 'recommended',
      stale: '3 d ago',
    });
  });
});

describe('reasonLine', () => {
  it('names introduced CRITICAL/HIGH', () => {
    const w = minor(result('1.25.5', { critical: 1, high: 2 }, { high: 1 }));
    expect(reasonLine(w, [w])).toBe('Fixes 1 CRITICAL and 2 HIGH, introduces 1 HIGH.');
  });
  it('lists three severities with commas', () => {
    const w = minor(result('1.25.5', { medium: 1, low: 2, unknown: 1 }));
    expect(reasonLine(w, [w])).toBe(
      'Fixes 1 MEDIUM, 2 LOW and 1 UNKNOWN, introduces 0 CRITICAL/HIGH.',
    );
  });
});
