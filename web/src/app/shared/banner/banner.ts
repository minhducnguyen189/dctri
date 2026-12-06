import { ChangeDetectionStrategy, Component, input } from '@angular/core';

export type BannerTone = 'warn' | 'err' | 'info';

/** Stitched notice box for warnings and errors. Content is projected. */
@Component({
  selector: 'app-banner',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.err]': 'tone() === "err"', '[class.info]': 'tone() === "info"' },
  template: `<ng-content />`,
  styles: `
    :host {
      display: block; margin: 14px 0 0; padding: 12px 14px;
      border-radius: 12px; font-size: 13.5px; color: var(--ink);
      background: var(--warn-bg); outline: 1.5px dashed var(--warn-st); outline-offset: -5px;
    }
    :host(.err) { background: var(--err-bg); outline-color: var(--err-st); }
    :host(.info) { background: var(--info-bg); outline-color: var(--info-st); }
  `,
})
export class Banner {
  readonly tone = input<BannerTone>('warn');
}
