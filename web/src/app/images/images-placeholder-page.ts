import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  viewChild,
} from '@angular/core';

import { Banner } from '../shared/banner/banner';

/** Landing page after sign-in until story 008 adds the image list. */
@Component({
  selector: 'app-images-placeholder-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner],
  template: `
    <h1 #heading tabindex="-1">Images</h1>
    <app-banner tone="info">The image list arrives in the next update.</app-banner>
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
  `,
})
export class ImagesPlaceholderPage implements AfterViewInit {
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');

  /** Move focus to the page heading after navigation, as StatusPage does. */
  ngAfterViewInit(): void {
    this.heading().nativeElement.focus();
  }
}
