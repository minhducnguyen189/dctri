import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { MAT_DIALOG_DATA } from '@angular/material/dialog';

import { ImagesService } from '../core/images/images.service';
import { BulkDelete } from '../shared/bulk-delete/bulk-delete';
import { BulkDeleteFrame } from '../shared/bulk-delete/bulk-delete-frame';
import { imageLabel, removeImage } from './image-delete-outcome';
import { formatSize } from './image-rows';
import { UnusedImage, totalSize } from './unused-images';

export interface DeleteSelectedDialogData {
  /** Ticked images no container uses. */
  images: UnusedImage[];
  /** Ticked images a container uses, which are kept. */
  inUse: UnusedImage[];
}

/** Deletes the images ticked on the Images page, naming every tag that goes with them. */
@Component({
  selector: 'app-delete-selected-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [BulkDeleteFrame],
  templateUrl: './delete-selected-dialog.html',
  styleUrl: '../shared/bulk-delete/bulk-delete.scss',
})
export class DeleteSelectedDialog {
  private readonly service = inject(ImagesService);
  protected readonly data = inject<DeleteSelectedDialogData>(MAT_DIALOG_DATA);
  protected readonly size = formatSize(totalSize(this.data.images));
  readonly run = new BulkDelete<UnusedImage>((i) => removeImage(this.service, i.id));
  protected readonly label = imageLabel;
  protected readonly formatSize = formatSize;
}
