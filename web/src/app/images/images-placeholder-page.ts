import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  inject,
  viewChild,
} from '@angular/core';

import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
import { Banner } from '../shared/banner/banner';

/** Landing page after sign-in until story 008 adds the image list. */
@Component({
  selector: 'app-images-placeholder-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner],
  template: `
    <h1 #heading tabindex="-1">Images</h1>
    @if (runtimeDown()) {
      <p class="unavailable">Image list unavailable until the runtime is reachable.</p>
    } @else {
      <app-banner tone="info">The image list arrives in the next update.</app-banner>
    }
  `,
  styles: `
    h1 {
      margin: 0 0 4px;
      font-size: 24px;
      font-weight: 800;
      letter-spacing: -0.01em;
      line-height: 1.25;
    }
    h1:focus {
      outline: none;
    }
    app-banner {
      max-width: 640px;
    }
    .unavailable {
      max-width: 640px;
      margin: 14px 0 0;
      padding: 18px 20px;
      color: var(--muted);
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
  `,
})
export class ImagesPlaceholderPage implements AfterViewInit {
  private readonly runtime = inject(RuntimeStatusService);
  protected readonly runtimeDown = computed(() => this.runtime.state().kind === 'down');
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');

  /** Move focus to the page heading after navigation, as StatusPage does. */
  ngAfterViewInit(): void {
    this.heading().nativeElement.focus();
  }
}
