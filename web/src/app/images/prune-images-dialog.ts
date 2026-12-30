import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';

import { PruneImagesResult } from '../core/images/images.model';
import { ImagesService } from '../core/images/images.service';
import { Banner } from '../shared/banner/banner';
import { formatSize } from './image-rows';
import { UnusedImage, totalSize } from './unused-images';

export interface PruneImagesDialogData {
  /** What the engine will delete, as the page last saw it. */
  images: UnusedImage[];
  engine: 'docker' | 'podman';
}

/** undefined on Cancel/Esc. Other failures stay in the dialog. */
export type PruneImagesDialogResult =
  Extract<PruneImagesResult, { kind: 'ok' | 'runtime-down' }> | undefined;

export type PruneState =
  | { kind: 'confirm' }
  | { kind: 'pruning' }
  | { kind: 'error'; error: Exclude<PruneImagesResult, { kind: 'ok' | 'runtime-down' }> };

/** Quick delete: the engine's own `image prune`, after one confirmation. */
@Component({
  selector: 'app-prune-images-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, MatButton],
  templateUrl: './prune-images-dialog.html',
  styleUrls: ['./scan-all-dialog.scss', '../shared/bulk-delete/bulk-delete.scss'],
})
export class PruneImagesDialog {
  private readonly service = inject(ImagesService);
  private readonly ref =
    inject<MatDialogRef<PruneImagesDialog, PruneImagesDialogResult>>(MatDialogRef);
  private readonly data = inject<PruneImagesDialogData>(MAT_DIALOG_DATA);
  readonly engine = this.data.engine;
  readonly count = this.data.images.length;
  /** Images pulled only by digest, which Docker's prune deletes too. */
  readonly byDigest = this.data.images.filter((i) => i.names.length > 0).length;
  readonly size = formatSize(totalSize(this.data.images));
  readonly state = signal<PruneState>({ kind: 'confirm' });

  cancel(): void {
    if (this.state().kind !== 'pruning') this.ref.close();
  }

  confirm(): void {
    if (this.state().kind === 'pruning') return;
    this.state.set({ kind: 'pruning' });
    this.ref.disableClose = true;
    this.service.prune().subscribe((r) => {
      this.ref.disableClose = false;
      if (r.kind === 'ok' || r.kind === 'runtime-down') this.ref.close(r);
      else this.state.set({ kind: 'error', error: r });
    });
  }
}
