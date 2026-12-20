import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';

import { CompareGroup, CompareGroupKey } from '../core/scans/scans.model';
import { SeverityCounts, countsText } from '../shared/severity-counts/severity-counts';

/** Each group's name and what it means, as the cards and table heading show them. */
export const COMPARE_GROUPS: Readonly<
  Record<CompareGroupKey, { name: string; sub: string; heading: string; none: string }>
> = {
  fixed: {
    name: 'Fixed',
    sub: 'In the older scan only',
    heading: 'Fixed CVEs',
    none: 'No CVE in the older scan is missing from the newer one.',
  },
  new: {
    name: 'New',
    sub: 'In the newer scan only',
    heading: 'New CVEs',
    none: 'No CVE in the newer scan is missing from the older one.',
  },
  still: {
    name: 'Still present',
    sub: 'In both scans',
    heading: 'Still present',
    none: 'No CVE is in both scans.',
  },
};

/** An evaluation's group names (story 017): what upgrading from → to would do. */
export function candidateGroupInfo(
  key: CompareGroupKey,
  from: string,
  to: string,
): { name: string; sub: string; heading: string; none: string } {
  switch (key) {
    case 'fixed':
      return { name: 'Would fix', sub: `In ${from} only`, heading: 'Would fix', none: 'None' };
    case 'new':
      return {
        name: 'Would introduce',
        sub: `In ${to} only`,
        heading: 'Would introduce',
        none: 'None',
      };
    default:
      return { name: 'Still present', sub: 'In both', heading: 'Still present', none: 'None' };
  }
}

/**
 * One group of a comparison (story 015) as a toggle button: its name, total
 * and counts per severity, or "None". Exactly one card is pressed; it picks
 * the group the table lists. An empty group can be pressed too, to see its
 * "None". Colour is never the only signal: the pressed card has a solid
 * outline and the hint "Showing".
 */
@Component({
  selector: 'button[appCompareGroup]',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [SeverityCounts],
  host: {
    type: 'button',
    class: 'grp',
    '[class]': '"grp " + key()',
    '[class.pressed]': 'pressed()',
    '[attr.aria-pressed]': 'pressed()',
    '[attr.aria-label]': 'label()',
    '(click)': 'select.emit(key())',
  },
  template: `
    @if (pressed()) {
      <span class="hint" aria-hidden="true">✓ Showing</span>
    }
    <span class="name" aria-hidden="true">
      <svg
        width="15"
        height="15"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="3"
        aria-hidden="true"
      >
        @switch (key()) {
          @case ('fixed') {
            <path d="M5 12l5 5 9-10" />
          }
          @case ('new') {
            <path d="M12 5v14M5 12h14" />
          }
          @default {
            <path d="M5 9h14M5 15h14" />
          }
        }
      </svg>
      {{ info().name }}
    </span>
    <span class="sub" aria-hidden="true">{{ info().sub }}</span>
    @if (total() === 0) {
      <span class="none" aria-hidden="true">None</span>
    } @else {
      <b aria-hidden="true">{{ total() }}</b>
      <app-severity-counts [counts]="group().counts" aria-hidden="true" />
    }
  `,
  styles: `
    :host {
      position: relative;
      display: flex;
      flex-direction: column;
      align-items: flex-start;
      gap: 6px;
      min-width: 0;
      padding: 14px 18px;
      border: 0;
      text-align: left;
      font: inherit;
      color: var(--ink);
      cursor: pointer;
      background-color: var(--card);
      background-image: var(--felt);
      background-size: 3px 3px;
      border-radius: var(--radius-md);
      outline: 1.5px dashed var(--stitch);
      outline-offset: -7px;
      box-shadow:
        0 2px 0 rgba(43, 36, 32, 0.12),
        0 8px 18px rgba(43, 36, 32, 0.16);
      transition:
        transform 0.12s ease-out,
        box-shadow 0.12s ease-out;
    }
    :host(:hover:not(.pressed)) {
      transform: translateY(-1px);
    }
    :host(:focus-visible) {
      box-shadow:
        0 0 0 2px var(--bg),
        0 0 0 4px var(--ink);
    }
    :host(.pressed) {
      outline: 2.5px solid var(--ink);
      outline-offset: -6px;
      box-shadow: 0 1px 0 rgba(43, 36, 32, 0.12);
    }
    @media (prefers-reduced-motion: reduce) {
      :host {
        transition: none;
      }
      :host(:hover:not(.pressed)) {
        transform: none;
      }
    }
    .hint {
      position: absolute;
      bottom: 12px;
      right: 14px;
      font-size: 11.5px;
      font-weight: 700;
    }
    .name {
      display: flex;
      align-items: center;
      gap: 7px;
      font-size: 15px;
      font-weight: 800;
    }
    :host(.fixed) svg {
      color: var(--ok-st);
    }
    :host(.new) svg {
      color: var(--red-t);
    }
    :host(.still) svg {
      color: var(--muted);
    }
    .sub {
      margin-top: -4px;
      color: var(--muted);
      font-size: 12.5px;
      font-weight: 600;
    }
    b {
      font-size: 28px;
      font-weight: 800;
      line-height: 1;
      font-variant-numeric: tabular-nums;
    }
    .none {
      color: var(--muted);
      font-size: 15px;
      font-weight: 800;
    }
    app-severity-counts {
      flex-wrap: wrap;
    }
  `,
})
export class CompareGroupCard {
  readonly key = input.required<CompareGroupKey>();
  readonly group = input.required<CompareGroup>();
  readonly pressed = input(false);
  /** 'candidate': an evaluation's labels (story 017), naming fromTag and toTag. */
  readonly variant = input<'compare' | 'candidate'>('compare');
  readonly fromTag = input('');
  readonly toTag = input('');
  /** The group's size when group().rows holds only its first rows. */
  readonly count = input<number | null>(null);
  readonly select = output<CompareGroupKey>();

  readonly info = computed(() =>
    this.variant() === 'candidate'
      ? candidateGroupInfo(this.key(), this.fromTag(), this.toTag())
      : COMPARE_GROUPS[this.key()],
  );
  readonly total = computed(() => this.count() ?? this.group().rows.length);
  /**
   * "Fixed: 2 CVEs (1 critical, 1 high, 0 medium, 0 low, 0 unknown), in the
   * older scan only", or "New: none, in the newer scan only".
   */
  readonly label = computed(() => {
    const n = this.total();
    const what =
      n === 0 ? 'none' : `${n} CVE${n === 1 ? '' : 's'} (${countsText(this.group().counts)})`;
    return `${this.info().name}: ${what}, ${this.info().sub.toLowerCase()}`;
  });
}
