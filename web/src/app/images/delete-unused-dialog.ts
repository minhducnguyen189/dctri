import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { MAT_DIALOG_DATA } from '@angular/material/dialog';

import { ImagesService } from '../core/images/images.service';
import { BulkDelete } from '../shared/bulk-delete/bulk-delete';
import { BulkDeleteFrame } from '../shared/bulk-delete/bulk-delete-frame';
import { imageLabel, removeImage } from './image-delete-outcome';
import { formatSize } from './image-rows';
import { UnusedImage, totalSize } from './unused-images';

export interface DeleteUnusedDialogData {
  images: UnusedImage[];
}

/** Deletes unused images: untagged leftovers by default; images with a name only when asked. */
@Component({
  selector: 'app-delete-unused-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [BulkDeleteFrame],
  templateUrl: './delete-unused-dialog.html',
  styleUrl: '../shared/bulk-delete/bulk-delete.scss',
})
export class DeleteUnusedDialog {
  private readonly service = inject(ImagesService);
  private readonly images = inject<DeleteUnusedDialogData>(MAT_DIALOG_DATA).images;

  readonly namedCount = this.images.filter((i) => i.names.length > 0).length;
  readonly includeNamed = signal(false);
  readonly chosen = computed(() =>
    this.includeNamed() ? this.images : this.images.filter((i) => i.names.length === 0),
  );
  readonly size = computed(() => formatSize(totalSize(this.chosen())));
  readonly run = new BulkDelete<UnusedImage>((i) => removeImage(this.service, i.id));
  protected readonly label = imageLabel;
  protected readonly formatSize = formatSize;
}
