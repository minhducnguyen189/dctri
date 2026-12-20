import { Evaluation, isEvaluationActive } from '../core/evaluations/evaluations.model';
import { TagList } from '../core/registry/registry.model';
import { SeverityCountsData } from '../core/scans/scans.model';
import { relativeTime } from '../scans/scan-time';

/**
 * Suggest (story 018): which newer tags to evaluate, and which of the
 * evaluated ones to recommend. Pure functions; the Upgrade tab and
 * SuggestionCard draw the results.
 */

export type CandidateLine = 'same-minor' | 'same-major';

export interface Candidate {
  tag: string;
  line: CandidateLine;
}

export const LINE_LABELS: Record<CandidateLine, string> = {
  'same-minor': 'Same minor',
  'same-major': 'Same major',
};

/** A succeeded evaluation is reused for this long (story 017's scan.DBMaxAge). */
export const SUGGEST_REUSE_MS = 24 * 60 * 60_000;

/** The newest same-minor then same-major tag; never a newer major. */
export function pickCandidates(list: TagList): Candidate[] {
  if (!list.versioned) return [];
  const out: Candidate[] = [];
  const add = (tag: string | undefined, line: CandidateLine) => {
    if (tag && !out.some((c) => c.tag === tag)) out.push({ tag, line });
  };
  add(list.sameMinor[0], 'same-minor');
  add(list.sameMajor[0], 'same-major');
  return out;
}

/** Why Suggest is disabled; null when there are candidates. */
export type SuggestDisabled =
  | { kind: 'not-version'; tag: string }
  | { kind: 'major-only' }
  | { kind: 'up-to-date'; tag: string };

export function suggestDisabledReason(list: TagList): SuggestDisabled | null {
  if (pickCandidates(list).length) return null;
  if (!list.versioned) return { kind: 'not-version', tag: list.current };
  if (list.newerMajor.length) return { kind: 'major-only' };
  return { kind: 'up-to-date', tag: list.current };
}

/** The reason as plain text, for the button's title and the hint. */
export function suggestDisabledText(r: SuggestDisabled): string {
  switch (r.kind) {
    case 'not-version':
      return `${r.tag} isn’t a version number. Pick a tag below to evaluate.`;
    case 'major-only':
      return 'Only newer major versions exist, and they aren’t suggested. Evaluate one manually.';
    case 'up-to-date':
      return `${r.tag} is already the newest version. Pick another tag below to evaluate.`;
  }
}

/** Reuse e instead of starting a new evaluation: active, or succeeded under 24 h ago. */
export function reusable(e: Evaluation | null | undefined, now: Date): boolean {
  if (!e) return false;
  if (isEvaluationActive(e)) return true;
  return (
    e.status === 'succeeded' &&
    !!e.finishedAt &&
    now.getTime() - new Date(e.finishedAt).getTime() < SUGGEST_REUSE_MS
  );
}

/** One card row: a candidate and its newest evaluation against the current tag. */
export interface SuggestionRow {
  candidate: Candidate;
  evaluation: Evaluation | null;
}

export type Suggestion =
  | { kind: 'running'; done: number; total: number }
  /** stale: how long ago the oldest result finished, when over 24 h ("3 days ago"). */
  | { kind: 'recommended'; tag: string; reason: string; stale: string | null }
  | { kind: 'none'; stale: string | null }
  /** Every row failed, lost its results, or has no evaluation. */
  | { kind: 'failed' };

const ch = (c: SeverityCountsData) => c.critical + c.high;

/** A row with usable results: succeeded and both groups present. */
function scored(r: SuggestionRow): Evaluation | null {
  const e = r.evaluation;
  return e?.status === 'succeeded' && e.wouldFix && e.wouldIntroduce ? e : null;
}

const fixedCH = (e: Evaluation) => ch(e.wouldFix!.counts);
const introducedCH = (e: Evaluation) => ch(e.wouldIntroduce!.counts);

function eligible(e: Evaluation): boolean {
  return e.wouldFix!.total > 0 && introducedCH(e) <= fixedCH(e);
}

/** AC 2 order: most C+H fixed, then fewest C+H introduced, then same-minor first. */
function compare(a: SuggestionRow, b: SuggestionRow): number {
  const ea = scored(a)!;
  const eb = scored(b)!;
  return (
    fixedCH(eb) - fixedCH(ea) ||
    introducedCH(ea) - introducedCH(eb) ||
    lineRank(a.candidate.line) - lineRank(b.candidate.line)
  );
}

const lineRank = (l: CandidateLine) => (l === 'same-minor' ? 0 : 1);

/** AC 2 and 3: the recommendation once no candidate is active. */
export function rankCandidates(rows: SuggestionRow[], now: Date): Suggestion {
  const active = rows.filter((r) => isEvaluationActive(r.evaluation)).length;
  if (active) return { kind: 'running', done: rows.length - active, total: rows.length };
  const done = rows.filter((r) => scored(r));
  if (!done.length) return { kind: 'failed' };
  const stale = staleness(done, now);
  const ranked = done.filter((r) => eligible(scored(r)!)).sort(compare);
  if (!ranked.length) return { kind: 'none', stale };
  return {
    kind: 'recommended',
    tag: ranked[0].candidate.tag,
    reason: reasonLine(ranked[0], rows),
    stale,
  };
}

function staleness(done: SuggestionRow[], now: Date): string | null {
  const oldest = done
    .map((r) => r.evaluation!.finishedAt)
    .filter((t): t is string => !!t)
    .sort()[0];
  if (!oldest || now.getTime() - new Date(oldest).getTime() < SUGGEST_REUSE_MS) return null;
  return relativeTime(oldest, now);
}

const SEVERITIES: readonly [keyof SeverityCountsData, string][] = [
  ['critical', 'CRITICAL'],
  ['high', 'HIGH'],
  ['medium', 'MEDIUM'],
  ['low', 'LOW'],
  ['unknown', 'UNKNOWN'],
];

function listCounts(c: SeverityCountsData, keys: (keyof SeverityCountsData)[]): string {
  const parts = SEVERITIES.filter(([k]) => keys.includes(k) && c[k] > 0).map(
    ([k, label]) => `${c[k]} ${label}`,
  );
  return parts.length <= 1
    ? (parts[0] ?? '')
    : `${parts.slice(0, -1).join(', ')} and ${parts[parts.length - 1]}`;
}

/** "Fixes 3 CRITICAL and 16 HIGH, introduces 0 CRITICAL/HIGH." plus tie and failure clauses. */
export function reasonLine(winner: SuggestionRow, rows: SuggestionRow[]): string {
  const e = scored(winner)!;
  const fix = e.wouldFix!.counts;
  const intro = e.wouldIntroduce!.counts;
  const fixed = ch(fix)
    ? listCounts(fix, ['critical', 'high'])
    : listCounts(fix, ['medium', 'low', 'unknown']);
  const introduced = ch(intro) ? listCounts(intro, ['critical', 'high']) : '0 CRITICAL/HIGH';
  let line = `Fixes ${fixed}, introduces ${introduced}.`;
  for (const r of rows) {
    if (r === winner) continue;
    const o = scored(r);
    const tag = r.candidate.tag;
    if (!o) {
      if (!isEvaluationActive(r.evaluation)) line += ` ${tag} couldn’t be evaluated.`;
    } else if (eligible(o) && fixedCH(o) === fixedCH(e)) {
      line +=
        introducedCH(o) !== introducedCH(e)
          ? ` ${tag} fixes as many but introduces more CRITICAL/HIGH.`
          : ` ${tag} fixes as many; ${winner.candidate.tag} is the smaller jump.`;
    }
  }
  return line;
}
