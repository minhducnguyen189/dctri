import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';

import { ScanJob } from '../core/scans/scans.model';
import { SeverityCounts, countsText } from '../shared/severity-counts/severity-counts';
import { StatusChip } from '../shared/status-chip/status-chip';

/**
 * The Images page's Latest scan cell (story 011): Not scanned, Queued,
 * Scanning…, Scan failed (a button that toggles the error row) or the
 * severity counts.
 */
@Component({
  selector: 'app-scan-cell',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, SeverityCounts, StatusChip],
  template: `
    @let j = job();
    @switch (j?.status) {
      @case ('queued') {
        <app-status-chip tone="neutral" label="Queued" />
      }
      @case ('running') {
        <app-status-chip tone="run" label="Scanning…" />
      }
      @case ('failed') {
        <button
          type="button"
          class="failed"
          [attr.aria-expanded]="expanded()"
          [attr.aria-controls]="errorId()"
          [title]="j!.error"
          (click)="toggleError.emit()"
        >
          <svg
            width="12"
            height="12"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="3"
            aria-hidden="true"
          >
            <path d="M6 6l12 12M18 6L6 18" />
          </svg>
          Scan failed
          <svg
            class="caret"
            [class.up]="expanded()"
            width="10"
            height="10"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="3"
            aria-hidden="true"
          >
            <path d="M6 9l6 6 6-6" />
          </svg>
        </button>
      }
      @case ('succeeded') {
        <a
          class="counts-link"
          [routerLink]="['/scans', j!.id]"
          [attr.aria-label]="'View scan result: ' + countsText(j!.counts!)"
        >
          <app-severity-counts [counts]="j!.counts!" [scannedAt]="j!.finishedAt" />
        </a>
      }
      @default {
        <span class="none">Not scanned</span>
      }
    }
  `,
  styles: `
    :host {
      display: inline-flex;
      align-items: center;
    }
    .counts-link {
      display: inline-flex;
      padding: 2px;
      border-radius: 9px;
      color: inherit;
      text-decoration: none;
      transition: transform 0.12s ease-out;
      &:hover {
        transform: translateY(-1px);
      }
      &:focus-visible {
        outline: 2px solid var(--ink);
        outline-offset: 2px;
      }
    }
    .none {
      color: var(--muted);
      font-style: italic;
      font-weight: 700;
      font-size: 13px;
    }
    .failed {
      display: inline-flex;
      align-items: center;
      gap: 5px;
      min-height: 32px;
      padding: 0 12px;
      border: 0;
      border-radius: 999px;
      background: var(--red);
      color: #fff;
      font: inherit;
      font-size: 12px;
      font-weight: 800;
      white-space: nowrap;
      cursor: pointer;
      outline: 1px dashed rgba(255, 255, 255, 0.6);
      outline-offset: -3px;
      &:focus-visible {
        box-shadow:
          0 0 0 2px var(--bg),
          0 0 0 4px var(--ink);
      }
    }
    .caret {
      transition: transform 0.15s ease-out;
    }
    .caret.up {
      transform: rotate(180deg);
    }
    @media (prefers-reduced-motion: reduce) {
      .caret,
      .counts-link {
        transition: none;
      }
      .counts-link:hover {
        transform: none;
      }
    }
  `,
})
export class ScanCell {
  readonly job = input<ScanJob | undefined>(undefined);
  /** Whether the error row under this row is open. */
  readonly expanded = input(false);
  /** The error row's id, for aria-controls. */
  readonly errorId = input<string | null>(null);
  readonly toggleError = output<void>();

  protected readonly countsText = countsText;
}
