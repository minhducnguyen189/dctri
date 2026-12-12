import { formatDate } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  LOCALE_ID,
  computed,
  inject,
  input,
} from '@angular/core';

import { Severity, SeverityCountsData } from '../../core/scans/scans.model';

interface Pill {
  key: keyof SeverityCountsData;
  letter: string;
  n: number;
}

/** One severity: its counts key, API value, pill letter, label and CSS class (= key). */
export interface SeverityInfo {
  key: keyof SeverityCountsData;
  value: Severity;
  letter: string;
  label: string;
}

/** The five severities, most severe first. */
export const SEVERITIES: readonly SeverityInfo[] = [
  { key: 'critical', value: 'CRITICAL', letter: 'C', label: 'Critical' },
  { key: 'high', value: 'HIGH', letter: 'H', label: 'High' },
  { key: 'medium', value: 'MEDIUM', letter: 'M', label: 'Medium' },
  { key: 'low', value: 'LOW', letter: 'L', label: 'Low' },
  { key: 'unknown', value: 'UNKNOWN', letter: 'U', label: 'Unknown' },
];

const ORDER = SEVERITIES;

/** "0 critical, 2 high, 5 medium, 1 low, 0 unknown" */
export function countsText(c: SeverityCountsData): string {
  return ORDER.map(({ key }) => `${c[key]} ${key}`).join(', ');
}

/**
 * A scan's findings as five fixed-width pills, C H M L U (stories 011, 013).
 * Zero counts are outlined, not filled. Screen readers get one sentence.
 */
@Component({
  selector: 'app-severity-counts',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[attr.title]': 'title()' },
  template: `
    <span class="sr-only">{{ text() }}</span>
    @for (p of pills(); track p.key) {
      <span class="sev" [class]="'sev ' + p.key" [class.zero]="p.n === 0" aria-hidden="true"
        >{{ p.letter }} {{ p.n }}</span
      >
    }
  `,
  styles: `
    .sr-only {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip: rect(0 0 0 0);
      white-space: nowrap;
    }
    :host {
      position: relative;
      display: inline-flex;
      gap: 4px;
    }
    .sev {
      display: inline-block;
      min-width: 38px;
      padding: 2px 7px;
      border-radius: 7px;
      font-size: 12px;
      font-weight: 800;
      text-align: center;
      white-space: nowrap;
      outline: 1px dashed rgba(255, 255, 255, 0.6);
      outline-offset: -3px;
      box-shadow: 0 1px 0 rgba(0, 0, 0, 0.2);
    }
    .critical {
      background: var(--red);
      color: #fff;
    }
    .high {
      background: var(--orange);
      color: #fff;
    }
    .medium {
      background: var(--yellow);
      color: var(--ink-fixed);
      outline-color: rgba(43, 36, 32, 0.4);
    }
    .low {
      background: var(--denim);
      color: #fff;
    }
    .unknown {
      background: var(--gray);
      color: var(--ink-fixed);
      outline-color: rgba(43, 36, 32, 0.4);
    }
    .sev.zero {
      background: transparent;
      color: var(--muted);
      outline: 1px dashed var(--line);
      box-shadow: none;
    }
  `,
})
export class SeverityCounts {
  readonly counts = input.required<SeverityCountsData>();
  /** RFC 3339; shown as the hover title. */
  readonly scannedAt = input<string | null>(null);

  readonly pills = computed<Pill[]>(() =>
    ORDER.map(({ key, letter }) => ({ key, letter, n: this.counts()[key] })),
  );
  readonly text = computed(() => countsText(this.counts()));

  private readonly locale = inject(LOCALE_ID);
  readonly title = computed(() => {
    const at = this.scannedAt();
    return at ? `Scanned ${formatDate(at, 'yyyy-MM-dd HH:mm', this.locale)}` : null;
  });
}
