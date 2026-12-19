import { Injectable, signal } from '@angular/core';

import { ImageDetail } from '../core/images/images.model';

/**
 * The image the image page loaded, shared with its tab routes (Overview,
 * Upgrade). ImageDetailPage provides it and sets it; the tabs only render
 * once it is set.
 */
@Injectable()
export class ImageContext {
  readonly image = signal<ImageDetail | null>(null);
}
