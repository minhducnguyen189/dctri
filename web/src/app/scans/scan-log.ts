import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  OnInit,
  afterRenderEffect,
  effect,
  inject,
  input,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { MatButton } from '@angular/material/button';
import { Subscription } from 'rxjs';

import { pollWhile } from '../core/scans/poll';
import { ScansService } from '../core/scans/scans.service';
import { Banner } from '../shared/banner/banner';

/**
 * A scan's console log: dctri's steps and Trivy's output. While live it polls
 * and follows the newest line, unless the reader scrolled up. When live ends
 * it loads once more, for the last lines.
 */
@Component({
  selector: 'app-scan-log',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, MatButton],
  template: `
    @let t = text();
    @if (t) {
      <pre #box tabindex="0" role="region" aria-label="Scan log" (scroll)="onScroll()">{{ t }}</pre>
    } @else if (failed()) {
      <app-banner tone="err" role="alert">
        <strong>Couldn’t load the log.</strong>
        <div>
          <button matButton type="button" class="stitched retry" (click)="load()">Try again</button>
        </div>
      </app-banner>
    } @else if (t === null) {
      <p class="muted">Loading log…</p>
    } @else if (live()) {
      <p class="muted">Waiting for output…</p>
    } @else {
      <p class="muted">No log was saved for this scan.</p>
    }
  `,
  styles: `
    :host {
      display: block;
      margin: 0 0 16px;
    }
    pre {
      margin: 0;
      max-height: 26rem;
      overflow: auto;
      padding: 12px 14px;
      border-radius: 10px;
      background: var(--code);
      color: var(--ink);
      outline: 1px dashed var(--stitch);
      outline-offset: -4px;
      font-family: var(--font-mono);
      font-size: 12px;
      line-height: 1.5;
      white-space: pre-wrap;
      overflow-wrap: anywhere;
    }
    pre:focus-visible {
      outline: 2px solid var(--ink);
      outline-offset: 2px;
    }
    .muted {
      margin: 0;
      color: var(--muted);
    }
    .retry {
      margin-top: 10px;
    }
  `,
})
export class ScanLog implements OnInit {
  private readonly scans = inject(ScansService);
  private readonly box = viewChild<ElementRef<HTMLElement>>('box');
  private request?: Subscription;
  /** The newest line is in view, so keep it there. */
  private following = false;

  readonly scanId = input.required<string>();
  /** The scan is running: keep loading. */
  readonly live = input(false);

  /** null until the first answer. */
  readonly text = signal<string | null>(null);
  readonly failed = signal(false);

  constructor() {
    effect(() => {
      this.scanId();
      this.live();
      untracked(() => this.load());
    });
    pollWhile(this.live, () => {
      if (!this.request || this.request.closed) this.load();
    });
    afterRenderEffect(() => {
      this.text();
      const box = this.box()?.nativeElement;
      if (box && this.following) box.scrollTop = box.scrollHeight;
    });
    inject(DestroyRef).onDestroy(() => this.request?.unsubscribe());
  }

  ngOnInit(): void {
    this.following = this.live(); // a finished log is read from its start
  }

  /** Loads the log. A failure keeps the lines already shown. */
  load(): void {
    this.request?.unsubscribe();
    this.request = this.scans.log(this.scanId()).subscribe((r) => {
      this.failed.set(r.kind === 'failed');
      if (r.kind === 'ok') this.text.set(r.log);
    });
  }

  onScroll(): void {
    const box = this.box()!.nativeElement;
    this.following = box.scrollHeight - box.clientHeight - box.scrollTop < 24;
  }
}
