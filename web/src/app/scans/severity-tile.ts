import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';

import { Severity } from '../core/scans/scans.model';
import { SEVERITIES } from '../shared/severity-counts/severity-counts';

/**
 * One severity's count on the scan result page (story 012 AC 1, AC 3), as a
 * toggle button: pressing it shows only that severity. A zero count can't be
 * pressed, unless it already is (from the URL), so it can still be cleared.
 * Colour is never the only signal: a pressed tile has a solid outline and
 * the hint "Filtering".
 */
@Component({
  selector: 'button[appSeverityTile]',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    type: 'button',
    class: 'tile',
    '[class.pressed]': 'pressed()',
    '[class.zero]': 'count() === 0',
    '[attr.aria-pressed]': 'pressed()',
    '[attr.aria-disabled]': 'inert() ? "true" : null',
    '[attr.aria-label]': 'label()',
    '(click)': 'onClick()',
  },
  template: `
    @if (pressed()) {
      <span class="hint" aria-hidden="true">✓ Filtering</span>
    }
    <span
      class="sev"
      [class]="'sev ' + info().key"
      [class.zero]="count() === 0"
      aria-hidden="true"
      >{{ info().value }}</span
    >
    <b aria-hidden="true">{{ count() }}</b>
  `,
  styles: `
    :host {
      position: relative;
      display: flex;
      flex-direction: column;
      align-items: flex-start;
      gap: 6px;
      min-height: 76px;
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
    :host(:hover:not(.zero)) {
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
    :host(.zero) {
      box-shadow: none;
      cursor: default;
    }
    :host(.zero.pressed) {
      cursor: pointer;
    }
    @media (prefers-reduced-motion: reduce) {
      :host {
        transition: none;
      }
      :host(:hover:not(.zero)) {
        transform: none;
      }
    }
    b {
      font-size: 28px;
      font-weight: 800;
      line-height: 1;
      font-variant-numeric: tabular-nums;
    }
    :host(.zero) b {
      color: var(--muted);
    }
    .hint {
      position: absolute;
      top: 12px;
      right: 14px;
      font-size: 11.5px;
      font-weight: 700;
      color: var(--ink);
    }
    .sev {
      display: inline-block;
      min-width: 40px;
      padding: 2px 7px;
      border-radius: 7px;
      font-size: 12px;
      font-weight: 800;
      text-align: center;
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
export class SeverityTile {
  readonly severity = input.required<Severity>();
  readonly count = input.required<number>();
  readonly pressed = input(false);
  readonly toggle = output<Severity>();

  readonly info = computed(() => SEVERITIES.find((s) => s.value === this.severity())!);
  /** A zero tile ignores clicks, unless it is already pressed. */
  readonly inert = computed(() => this.count() === 0 && !this.pressed());
  /** "Critical: 3 CVEs. Show only critical" */
  readonly label = computed(() => {
    const { label, key } = this.info();
    const n = this.count();
    return `${label}: ${n} ${n === 1 ? 'CVE' : 'CVEs'}. Show only ${key}`;
  });

  onClick(): void {
    if (!this.inert()) this.toggle.emit(this.severity());
  }
}
