import { Clipboard } from '@angular/cdk/clipboard';
import { DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  inject,
  input,
  signal,
  viewChild,
} from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MatMenu, MatMenuItem, MatMenuTrigger } from '@angular/material/menu';
import { Observable, Subscription } from 'rxjs';

import { saveFile } from '../shared/save-file';
import { Report } from './report';
import { reportHtml } from './report-html';
import { reportMarkdown } from './report-markdown';

/** How long the button says "Copied". */
export const FEEDBACK_MS = 4_000;

let nextId = 0;

/**
 * The Export button and its menu: copy as Markdown, or download Markdown or
 * HTML. The report is loaded when the menu opens, not when an item is chosen:
 * browsers allow copying only directly in response to a click.
 */
@Component({
  selector: 'app-export-menu',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButton, MatMenu, MatMenuItem, MatMenuTrigger],
  template: `
    <button
      matButton
      type="button"
      class="stitched sm"
      [matMenuTriggerFor]="menu"
      (menuOpened)="opened()"
    >
      <span class="labels">
        <span class="label" [class.off]="copied()">
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <path d="M12 4v11M7 11l5 5 5-5M5 20h14" />
          </svg>
          Export
          <svg class="more" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 9l6 6 6-6" /></svg>
        </span>
        <span class="label" [class.off]="!copied()">
          <svg class="ok" viewBox="0 0 24 24" aria-hidden="true"><path d="M5 12l5 5 9-10" /></svg>
          Copied
        </span>
      </span>
    </button>
    <p role="status" [class.sr-only]="feedback() !== 'copy-failed'">{{ message() }}</p>

    <mat-menu #menu="matMenu" xPosition="before" aria-label="Export" [aria-describedby]="noteId">
      <p class="note" aria-live="polite" [id]="noteId">{{ menuNote() }}</p>
      <button mat-menu-item type="button" [disabled]="!report()" (click)="copy()">
        <svg matMenuItemIcon viewBox="0 0 24 24" aria-hidden="true">
          <rect x="8" y="8" width="12" height="12" rx="2" />
          <path d="M16 8V5a1 1 0 0 0-1-1H5a1 1 0 0 0-1 1v10a1 1 0 0 0 1 1h3" />
        </svg>
        Copy as Markdown
      </button>
      <button mat-menu-item type="button" [disabled]="!report()" (click)="saveMarkdown()">
        <svg matMenuItemIcon viewBox="0 0 24 24" aria-hidden="true">
          <path d="M12 4v11M7 11l5 5 5-5M5 20h14" />
        </svg>
        Download Markdown (.md)
      </button>
      <button mat-menu-item type="button" [disabled]="!report()" (click)="saveHtml()">
        <svg matMenuItemIcon viewBox="0 0 24 24" aria-hidden="true">
          <path d="M12 4v11M7 11l5 5 5-5M5 20h14" />
        </svg>
        Download HTML (.html)
      </button>
    </mat-menu>
  `,
  styles: `
    :host {
      display: block;
    }
    svg {
      flex: none;
      width: 14px;
      height: 14px;
      fill: none;
      stroke: currentColor;
      stroke-width: 2.5;
      stroke-linecap: round;
      stroke-linejoin: round;
    }
    .more {
      width: 12px;
      height: 12px;
    }
    .ok {
      color: var(--ok-st);
    }
    /* Both labels share one cell, so the button keeps its width. */
    .labels {
      display: grid;
    }
    .label {
      grid-area: 1 / 1;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: 6px;
    }
    .off {
      visibility: hidden;
    }
    p {
      max-width: 220px;
      margin: 4px 0 0;
      color: var(--red-t);
      font-size: 12.5px;
      font-weight: 700;
    }
    .note {
      max-width: none;
      margin: 0 12px 4px;
      padding: 4px 0 8px;
      color: var(--muted);
      font-size: 12.5px;
      font-weight: 700;
      line-height: 1.4;
      border-bottom: 1.5px dashed var(--line);
    }
    .mat-mdc-menu-item svg {
      width: 18px;
      height: 18px;
      margin-right: 12px;
      color: var(--muted);
      stroke-width: 2.2;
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
export class ExportMenu {
  /** What the export contains, e.g. "3 of 140 CVEs, as filtered". */
  readonly note = input.required<string>();
  /** Loads the report each time the menu opens; null when that failed. */
  readonly load = input.required<() => Observable<Report | null>>();
  /** There is nothing to export; note says why. */
  readonly disabled = input(false);

  readonly trigger = viewChild.required(MatMenuTrigger);

  private readonly clipboard = inject(Clipboard);
  private readonly document = inject(DOCUMENT);
  private request?: Subscription;
  private timer?: ReturnType<typeof setTimeout>;

  protected readonly noteId = `export-note-${nextId++}`;
  protected readonly report = signal<Report | null>(null);
  private readonly loading = signal(false);
  protected readonly feedback = signal<'none' | 'copied' | 'copy-failed'>('none');
  protected readonly copied = computed(() => this.feedback() === 'copied');
  protected readonly message = computed(
    () =>
      ({
        none: '',
        copied: 'Copied as Markdown',
        'copy-failed': 'Couldn’t copy. Download the Markdown file instead.',
      })[this.feedback()],
  );
  protected readonly menuNote = computed(() => {
    if (this.disabled() || this.report()) return this.note();
    return this.loading()
      ? 'Loading CVEs…'
      : 'Couldn’t load the CVEs. Open the menu again to retry.';
  });

  constructor() {
    inject(DestroyRef).onDestroy(() => {
      this.request?.unsubscribe();
      clearTimeout(this.timer);
    });
  }

  protected opened(): void {
    this.setFeedback('none');
    this.request?.unsubscribe();
    this.report.set(null);
    if (this.disabled()) return;
    this.loading.set(true);
    this.request = this.load()().subscribe((r) => {
      this.report.set(r);
      this.loading.set(false);
    });
  }

  protected copy(): void {
    const r = this.report();
    if (r) this.setFeedback(this.clipboard.copy(reportMarkdown(r)) ? 'copied' : 'copy-failed');
  }

  protected saveMarkdown(): void {
    const r = this.report();
    if (r) this.save(reportMarkdown(r), 'text/markdown', `${r.fileName}.md`);
  }

  protected saveHtml(): void {
    const r = this.report();
    if (r) this.save(reportHtml(r), 'text/html', `${r.fileName}.html`);
  }

  private save(content: string, type: string, name: string): void {
    saveFile(this.document, new Blob([content], { type: `${type};charset=utf-8` }), name);
  }

  private setFeedback(f: 'none' | 'copied' | 'copy-failed'): void {
    clearTimeout(this.timer);
    this.feedback.set(f);
    if (f === 'copied') this.timer = setTimeout(() => this.feedback.set('none'), FEEDBACK_MS);
  }
}
