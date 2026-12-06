import { ChangeDetectionStrategy, Component, input } from '@angular/core';

export type BannerTone = 'warn' | 'err' | 'info' | 'ok';

/** Stitched notice box for warnings, errors, info and success. Content is projected. */
@Component({
  selector: 'app-banner',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.err]': 'tone() === "err"', '[class.info]': 'tone() === "info"', '[class.ok]': 'tone() === "ok"' },
  template: `<ng-content />`,
  styles: `
    :host {
      display: block; margin: 14px 0 0; padding: 12px 14px;
      border-radius: 12px; font-size: 13.5px; color: var(--ink);
      background: var(--warn-bg); outline: 1.5px dashed var(--warn-st); outline-offset: -5px;
    }
    :host(.err) { background: var(--err-bg); outline-color: var(--err-st); }
    :host(.info) { background: var(--info-bg); outline-color: var(--info-st); }
    :host(.ok) { background: var(--ok-bg); outline-color: var(--ok-st); }
  `,
})
export class Banner {
  readonly tone = input<BannerTone>('warn');
}
