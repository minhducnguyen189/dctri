import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, linkedSignal } from '@angular/core';
import { RouterLink } from '@angular/router';

import { stateTone } from '../containers/container-filters';
import { StatusChip } from '../shared/status-chip/status-chip';
import { matchesQuery } from '../shared/table-search/matches-query';
import { TableSearch } from '../shared/table-search/table-search';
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
  imports: [DatePipe, RouterLink, StatusChip, TableSearch],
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

  /** Emptied when another image opens. */
  readonly query = linkedSignal<string | undefined, string>({
    source: () => this.image()?.id,
    computation: () => '',
  });
  /** The containers using the image that match the search. */
  readonly containers = computed(() =>
    (this.image()?.containers ?? []).filter((c) => matchesQuery(this.query(), c.name, c.state)),
  );

  protected readonly formatSize = formatSize;
  protected readonly shortId = shortId;
  protected readonly stateTone = stateTone;
}
