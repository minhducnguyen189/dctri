import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { RouterLink } from '@angular/router';

import { stateTone } from '../containers/container-filters';
import { StatusChip } from '../shared/status-chip/status-chip';
import { ImageContext } from './image-context';
import { formatSize, shortId } from './image-rows';

const REPO_ORDER = new Intl.Collator('en', { numeric: true, sensitivity: 'base' });

/**
 * Overview tab of the image page (/images/:id, story 009): tags, ID, size,
 * created date, scan history links and the containers using the image.
 */
@Component({
  selector: 'app-image-overview',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [DatePipe, RouterLink, StatusChip],
  templateUrl: './image-overview.html',
  styleUrl: './image-overview.scss',
})
export class ImageOverview {
  protected readonly image = inject(ImageContext).image;

  /** The image's distinct repositories, in natural order: one Scan history link each (story 014). */
  readonly repositories = computed(() => {
    const img = this.image();
    if (!img) return [];
    return [...new Set(img.tags.map((t) => t.repository))].sort(REPO_ORDER.compare);
  });

  protected readonly formatSize = formatSize;
  protected readonly shortId = shortId;
  protected readonly stateTone = stateTone;
}
