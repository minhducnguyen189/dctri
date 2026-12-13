import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';

import { ScanJob } from '../core/scans/scans.model';
import { SeverityCounts, countsText } from '../shared/severity-counts/severity-counts';
import { StatusChip } from '../shared/status-chip/status-chip';
import { relativeTime } from '../scans/scan-time';

/**
 * The Images page's Latest scan cell. Story 011: Not scanned, Queued,
 * Scanning…, Scan failed (a button that toggles the error row) or the
 * severity counts. Story 013: once an image has a succeeded scan, its counts
 * and "scanned 2 h ago" stay, with a small chip or "Rescan failed" button for
 * a newer job that is queued, running or failed.
 */
@Component({
  selector: 'app-scan-cell',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgTemplateOutlet, RouterLink, SeverityCounts, StatusChip],
  template: `
    @let s = shown();
    @let j = job();
    @if (s) {
      <span class="sum">
        <a
          class="counts-link"
          [routerLink]="['/scans', s.id]"
          [attr.aria-label]="'View scan result: ' + countsText(s.counts!)"
        >
          <app-severity-counts [counts]="s.counts!" [scannedAt]="s.finishedAt" />
        </a>
        <span class="meta">
          @if (s.finishedAt) {
            <time class="when" [attr.datetime]="s.finishedAt">scanned {{ ago() }}</time>
          }
          @if (j && j.id !== s.id) {
            @switch (j.status) {
              @case ('queued') {
                <app-status-chip tone="neutral" label="Queued" />
              }
              @case ('running') {
                <app-status-chip tone="run" label="Scanning…" />
              }
              @case ('failed') {
                <ng-container
                  *ngTemplateOutlet="failedBtn; context: { $implicit: j, label: 'Rescan failed' }"
                />
              }
            }
          }
        </span>
      </span>
    } @else {
      @switch (j?.status) {
        @case ('queued') {
          <app-status-chip tone="neutral" label="Queued" />
        }
        @case ('running') {
          <app-status-chip tone="run" label="Scanning…" />
        }
        @case ('failed') {
          <ng-container
            *ngTemplateOutlet="failedBtn; context: { $implicit: j, label: 'Scan failed' }"
          />
        }
        @default {
          <span class="none">Not scanned</span>
        }
      }
    }

    <ng-template #failedBtn let-f let-label="label">
      <button
        type="button"
        class="failed"
        [class.sm]="!!s"
        [attr.aria-expanded]="expanded()"
        [attr.aria-controls]="errorId()"
        [title]="f.error"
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
        {{ label }}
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
    </ng-template>
  `,
  styles: `
    :host {
      display: inline-flex;
      align-items: center;
    }
    .sum {
      display: inline-flex;
      flex-direction: column;
      align-items: flex-start;
      gap: 3px;
    }
    .meta {
      display: inline-flex;
      align-items: center;
      gap: 6px;
      min-height: 24px;
    }
    .meta:empty {
      display: none;
    }
    .when {
      color: var(--muted);
      font-size: 12.5px;
      font-weight: 600;
      white-space: nowrap;
    }
    .meta app-status-chip {
      padding: 1px 8px;
      font-size: 11.5px;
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
    .failed.sm {
      min-height: 24px;
      padding: 0 9px;
      font-size: 11.5px;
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
  /** The image's newest job (queued, running, failed or succeeded). */
  readonly job = input<ScanJob | undefined>(undefined);
  /** The image's newest succeeded job: the counts to show (story 013). */
  readonly summary = input<ScanJob | undefined>(undefined);
  /** The page's clock, for "scanned 2 h ago"; ticks every minute. */
  readonly now = input.required<Date>();
  /** Whether the error row under this row is open. */
  readonly expanded = input(false);
  /** The error row's id, for aria-controls. */
  readonly errorId = input<string | null>(null);
  readonly toggleError = output<void>();

  /** The succeeded scan to summarise: summary, or the newest job if that succeeded. */
  protected readonly shown = computed(() => {
    const s = this.summary();
    if (s?.counts) return s;
    const j = this.job();
    return j?.status === 'succeeded' && j.counts ? j : undefined;
  });
  protected readonly ago = computed(() => {
    const at = this.shown()?.finishedAt;
    return at ? relativeTime(at, this.now()) : '';
  });

  protected readonly countsText = countsText;
}
