import { ChangeDetectionStrategy, Component, input } from '@angular/core';

export type ChipTone = 'ok' | 'warn' | 'bad' | 'run' | 'neutral';

/** Pill with icon + text label; status never relies on color alone. */
@Component({
  selector: 'app-status-chip',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class]': '"chip " + tone()' },
  template: `
    @switch (tone()) {
      @case ('ok') {
        <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" aria-hidden="true"><path d="M5 12l5 5 9-10" /></svg>
      }
      @case ('warn') {
        <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" aria-hidden="true"><path d="M12 7v6M12 17h.01" /></svg>
      }
      @case ('run') {
        <span class="dot" aria-hidden="true"></span>
      }
      @case ('bad') {
        <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" /></svg>
      }
    }
    <span class="label">{{ label() }}</span>
  `,
  styles: `
    :host {
      display: inline-flex; align-items: center; gap: 5px;
      border-radius: 999px; padding: 3px 11px;
      font-size: 12px; font-weight: 800; white-space: nowrap;
      background: var(--card); color: var(--ink);
      outline: 1px dashed var(--stitch); outline-offset: -3px;
    }
    :host(.ok) { background: var(--green-t); color: #fff; outline-color: rgba(255, 255, 255, 0.6); }
    :host(.bad) { background: var(--red); color: #fff; outline-color: rgba(255, 255, 255, 0.6); }
    :host(.run) { background: var(--denim); color: #fff; outline-color: rgba(255, 255, 255, 0.6); }
    .dot { width: 8px; height: 8px; border-radius: 50%; background: currentColor; opacity: 0.85; }
    @media (prefers-reduced-motion: no-preference) { .dot { animation: pulse 1.4s ease-in-out infinite; } }
    @keyframes pulse { 50% { opacity: 0.35; } }
    :host(.warn) { background: var(--yellow); color: var(--ink-fixed); outline-color: rgba(43, 36, 32, 0.4); }
  `,
})
export class StatusChip {
  readonly tone = input<ChipTone>('neutral');
  readonly label = input.required<string>();
}
