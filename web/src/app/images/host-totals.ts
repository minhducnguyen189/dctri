import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

import { HostTotalsData } from './image-rows';

/**
 * The Images page's host totals (story 013 AC 4): images scanned / total,
 * and CRITICAL and HIGH summed over each image's latest succeeded scan.
 * Static, not filters. null renders a skeleton while the image list loads.
 */
@Component({
  selector: 'app-host-totals',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    role: 'region',
    'aria-label': 'Host totals',
    '[attr.aria-busy]': 'totals() ? null : "true"',
  },
  template: `
    @let t = totals();
    <dl class="tile">
      <dt class="lbl">Images scanned</dt>
      <dd>
        @if (t) {
          <b
            >{{ t.scanned }} <span class="of">/ {{ t.images }}</span
            ><span class="sr-only"> of {{ t.images }} images</span></b
          >
          <span class="bar" aria-hidden="true"><i [style.width.%]="percent()"></i></span>
        } @else {
          <span class="skel big"></span>
          <span class="skel thin"></span>
        }
      </dd>
    </dl>
    @for (s of severities; track s.key) {
      <dl class="tile" [class.zero]="t && t[s.key] === 0">
        <dt>
          <span class="sev" [class]="'sev ' + s.key">{{ s.label }}</span>
        </dt>
        <dd>
          @if (t) {
            <b>{{ t[s.key] }}</b>
          } @else {
            <span class="skel big narrow"></span>
          }
          <span class="cap">across latest scans</span>
        </dd>
      </dl>
    }
  `,
  styles: `
    :host {
      display: grid;
      grid-template-columns: repeat(3, minmax(0, 1fr));
      gap: 14px;
      margin: 14px 0 16px;
    }
    @media (max-width: 720px) {
      :host {
        grid-template-columns: 1fr;
      }
    }
    dl,
    dd {
      margin: 0;
    }
    .tile {
      display: flex;
      flex-direction: column;
      align-items: flex-start;
      gap: 6px;
      min-height: 76px;
      padding: 14px 18px;
      background-color: var(--card);
      background-image: var(--felt);
      background-size: 3px 3px;
      border-radius: var(--radius-md);
      outline: 1.5px dashed var(--stitch);
      outline-offset: -7px;
      box-shadow:
        0 2px 0 rgba(43, 36, 32, 0.12),
        0 8px 18px rgba(43, 36, 32, 0.16);
    }
    dd {
      display: flex;
      flex-direction: column;
      align-items: flex-start;
      gap: 6px;
      width: 100%;
    }
    .lbl {
      color: var(--muted);
      font-size: 12px;
      font-weight: 800;
      text-transform: uppercase;
      letter-spacing: 0.04em;
    }
    b {
      font-size: 28px;
      font-weight: 800;
      line-height: 1;
      font-variant-numeric: tabular-nums;
    }
    .of {
      font-size: 18px;
      color: var(--muted);
    }
    .zero b {
      color: var(--muted);
    }
    .cap {
      color: var(--muted);
      font-size: 12.5px;
    }
    .bar {
      display: block;
      width: 100%;
      height: 8px;
      border-radius: 4px;
      overflow: hidden;
      background: var(--gray);
      i {
        display: block;
        height: 100%;
        background: var(--green);
      }
    }
    .sev {
      display: inline-block;
      min-width: 40px;
      padding: 2px 7px;
      border-radius: 7px;
      font-size: 12px;
      font-weight: 800;
      text-align: center;
      color: #fff;
      outline: 1px dashed rgba(255, 255, 255, 0.6);
      outline-offset: -3px;
      box-shadow: 0 1px 0 rgba(0, 0, 0, 0.2);
    }
    .critical {
      background: var(--red);
    }
    .high {
      background: var(--orange);
    }
    .skel {
      display: inline-block;
      height: 12px;
      border-radius: 6px;
      background: var(--line);
      opacity: 0.45;
    }
    .skel.big {
      width: 90px;
      height: 26px;
    }
    .skel.narrow {
      width: 40px;
    }
    .skel.thin {
      width: 100%;
      height: 8px;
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
export class HostTotals {
  readonly totals = input<HostTotalsData | null>(null);

  protected readonly severities = [
    { key: 'critical', label: 'CRITICAL' },
    { key: 'high', label: 'HIGH' },
  ] as const;

  protected readonly percent = computed(() => {
    const t = this.totals();
    return t && t.images > 0 ? Math.round((t.scanned / t.images) * 100) : 0;
  });
}
