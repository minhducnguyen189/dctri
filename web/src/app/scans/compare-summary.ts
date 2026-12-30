import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

import { SeverityCountsData } from '../core/scans/scans.model';
import { SEVERITIES } from '../shared/severity-counts/severity-counts';

/** The counts of the three groups of a comparison (stories 015, 017). */
export interface CompareCounts {
  fixed: SeverityCountsData;
  new: SeverityCountsData;
  still: SeverityCountsData;
}

export interface CompareVerdict {
  /** good: fewer CVEs; warn: more, or any new critical or high one; same: neither. */
  tone: 'good' | 'warn' | 'same';
  headline: string;
  detail: string;
}

const sum = (c: SeverityCountsData) => SEVERITIES.reduce((n, { key }) => n + c[key], 0);
const cves = (n: number) => `${n} CVE${n === 1 ? '' : 's'}`;
const capital = (s: string) => s[0].toUpperCase() + s.slice(1);

/**
 * The comparison in a sentence: "latest has 98 fewer CVEs than 26.8", with
 * "98 fixed, none added, 63 in both" under it. from and to name the two sides
 * as they read mid-sentence; a tag keeps its case (capitalize = false).
 */
export function compareVerdict(
  c: CompareCounts,
  from: string,
  to: string,
  capitalize = false,
): CompareVerdict {
  const fixed = sum(c.fixed);
  const added = sum(c.new);
  const still = sum(c.still);
  const before = fixed + still;
  const after = added + still;
  const start = capitalize ? capital(to) : to;

  let headline: string;
  if (before === 0 && after === 0) headline = `${start} has no CVEs, and neither does ${from}`;
  else if (after === 0) headline = `${start} has no CVEs; ${from} has ${before}`;
  else if (after < before)
    headline = `${start} has ${before - after} fewer ${noun(before - after)} than ${from}`;
  else if (after > before)
    headline = `${start} has ${after - before} more ${noun(after - before)} than ${from}`;
  else if (added === 0) headline = `${start} has the same ${cves(after)} as ${from}`;
  else headline = `${start} has as many CVEs as ${from}, but not the same ones`;

  const serious = [
    c.new.critical ? `${c.new.critical} critical` : '',
    c.new.high ? `${c.new.high} high` : '',
  ].filter(Boolean);
  const extra = serious.length ? ` (${serious.join(', ')})` : '';
  return {
    tone: serious.length || after > before ? 'warn' : after < before ? 'good' : 'same',
    headline,
    detail: `${fixed || 'None'} fixed, ${added || 'none'} added${extra}, ${still || 'none'} in both`,
  };
}

function noun(n: number): string {
  return n === 1 ? 'CVE' : 'CVEs';
}

/** The verdict's icon and headline, for use inside a heading. */
@Component({
  selector: 'app-compare-headline',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class]': 'verdict().tone' },
  template: `
    <svg
      width="20"
      height="20"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      stroke-width="2.5"
      stroke-linecap="round"
      stroke-linejoin="round"
      aria-hidden="true"
    >
      @switch (verdict().tone) {
        @case ('good') {
          <path d="M5 12l5 5 9-10" />
        }
        @case ('warn') {
          <path d="M12 4L2.5 20h19zM12 10v4M12 17v.01" />
        }
        @default {
          <path d="M5 9h14M5 15h14" />
        }
      }
    </svg>
    <span>{{ verdict().headline }}</span>
  `,
  styles: `
    :host {
      display: flex;
      align-items: flex-start;
      gap: 8px;
      line-height: 1.3;
    }
    svg {
      flex: none;
      margin-top: 1px;
      color: var(--muted);
    }
    :host(.good) svg {
      color: var(--ok-st);
    }
    :host(.warn) svg {
      color: var(--red-t);
    }
    span {
      min-width: 0;
      overflow-wrap: anywhere;
    }
  `,
})
export class CompareHeadline {
  readonly verdict = input.required<CompareVerdict>();
}

interface Row {
  key: string;
  label: string;
  before: number;
  fixed: number;
  added: number;
  after: number;
}

/**
 * Before and after per severity: what the first side has, what goes away, what
 * comes, and what the second side has. Every row adds up:
 * before − fixed + added = after. Unknown shows only when it has CVEs.
 *
 * A CVE in both scans counts under the newer scan's severity on both sides,
 * the only one the API returns.
 */
@Component({
  selector: 'app-compare-summary',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <table>
      <caption class="sr-only">
        CVEs by severity, before and after
      </caption>
      <thead>
        <tr>
          <th scope="col">Severity</th>
          <th scope="col">
            {{ from() }} <small>{{ fromNote() }}</small>
          </th>
          <th scope="col">Fixed</th>
          <th scope="col">Added</th>
          <th scope="col">
            {{ to() }} <small>{{ toNote() }}</small>
          </th>
        </tr>
      </thead>
      <tbody>
        @for (r of rows(); track r.key) {
          <tr [class.total]="r.key === 'total'">
            <th scope="row">
              @if (r.key !== 'total') {
                <i [class]="r.key" aria-hidden="true"></i>
              }
              {{ r.label }}
            </th>
            <td [class.zero]="!r.before">{{ r.before }}</td>
            <td [class]="r.fixed ? 'down' : 'zero'">{{ r.fixed ? '−' + r.fixed : 0 }}</td>
            <td [class]="r.added ? 'up' : 'zero'">{{ r.added ? '+' + r.added : 0 }}</td>
            <td class="after" [class.zero]="!r.after">{{ r.after }}</td>
          </tr>
        }
      </tbody>
    </table>
  `,
  styles: `
    :host {
      position: relative;
      display: block;
      overflow-x: auto;
    }
    table {
      width: 100%;
      min-width: 340px;
      table-layout: fixed;
      border-collapse: collapse;
      font-size: 14px;
      font-variant-numeric: tabular-nums;
    }
    th,
    td {
      padding: 6px 8px;
      text-align: right;
      border-bottom: 1.5px dashed var(--line);
    }
    th:first-child {
      width: 24%;
      text-align: left;
    }
    th:nth-child(3),
    th:nth-child(4) {
      width: 14%;
    }
    thead th {
      vertical-align: bottom;
      color: var(--muted);
      font-size: 12.5px;
      font-weight: 800;
      line-height: 1.3;
      overflow-wrap: anywhere;
      border-bottom-width: 2px;
    }
    small {
      display: block;
      font-size: 12px;
      font-weight: 600;
    }
    tbody th {
      font-weight: 700;
      white-space: nowrap;
    }
    td {
      font-weight: 700;
    }
    .total th,
    .total td {
      font-size: 16px;
      font-weight: 800;
      border-bottom: 0;
    }
    .zero {
      color: var(--muted);
      font-weight: 600;
    }
    .down {
      color: var(--ok-st);
    }
    .up {
      color: var(--red-t);
    }
    i {
      display: inline-block;
      width: 11px;
      height: 11px;
      margin-right: 6px;
      border-radius: 3px;
      vertical-align: -1px;
    }
    .critical {
      background: var(--red);
    }
    .high {
      background: var(--orange);
    }
    .medium {
      background: var(--yellow);
    }
    .low {
      background: var(--denim);
      box-shadow: 0 0 0 1px var(--line);
    }
    .unknown {
      background: var(--gray);
      box-shadow: 0 0 0 1px var(--line);
    }
    .sr-only {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip: rect(0 0 0 0);
      white-space: nowrap;
    }
  `,
})
export class CompareSummary {
  readonly counts = input.required<CompareCounts>();
  /** The two sides' column headings, and the smaller line under each. */
  readonly from = input.required<string>();
  readonly to = input.required<string>();
  readonly fromNote = input('');
  readonly toNote = input('');

  readonly rows = computed<Row[]>(() => {
    const c = this.counts();
    const row = (key: string, label: string, n: (s: SeverityCountsData) => number): Row => {
      const [fixed, added, still] = [n(c.fixed), n(c.new), n(c.still)];
      return { key, label, before: fixed + still, fixed, added, after: added + still };
    };
    return [
      ...SEVERITIES.map(({ key, label }) => row(key, label, (s) => s[key])).filter(
        (r) => r.key !== 'unknown' || r.before + r.after > 0,
      ),
      row('total', 'Total', sum),
    ];
  });
}
