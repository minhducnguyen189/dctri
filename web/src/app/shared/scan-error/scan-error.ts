import { ChangeDetectionStrategy, Component, input } from '@angular/core';

/** A failed scan's error text, as stored (story 011). Long errors scroll. */
@Component({
  selector: 'app-scan-error',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<pre>{{ text() }}</pre>`,
  styles: `
    :host {
      display: block;
      max-width: 900px;
    }
    pre {
      margin: 0;
      max-height: 12rem;
      overflow: auto;
      padding: 8px 12px;
      border-radius: 10px;
      background: var(--err-bg);
      color: var(--ink);
      outline: 1px dashed var(--err-st);
      outline-offset: -4px;
      font-family: var(--font-mono);
      font-size: 12px;
      white-space: pre-wrap;
      overflow-wrap: anywhere;
    }
  `,
})
export class ScanError {
  readonly text = input.required<string>();
}
