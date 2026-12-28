import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  inject,
  signal,
} from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';

import { RemoveImageResult } from '../core/images/images.model';
import { ImagesService } from '../core/images/images.service';
import { Banner } from '../shared/banner/banner';
import { formatSize } from './image-rows';
import { UnusedImage, totalSize } from './unused-images';

export interface DeleteUnusedDialogData {
  images: UnusedImage[];
}

/** 'changed' once a delete was tried, so the page reloads. undefined: cancelled before. */
export type DeleteUnusedDialogResult = 'changed' | undefined;

export interface SkippedImage {
  image: UnusedImage;
  why: string;
}

export type DeleteUnusedState =
  | { kind: 'confirm' }
  | { kind: 'deleting'; total: number; done: number }
  /** left: images not tried, after Stop or once the server or engine was lost. */
  | { kind: 'done'; left: number; lost: 'runtime-down' | 'server' | 'unreachable' | null };

/**
 * Deletes unused images one request at a time, so one refusal doesn't stop
 * the rest and a long cleanup can't time out. Untagged leftovers by default;
 * images with a name only when asked.
 */
@Component({
  selector: 'app-delete-unused-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, MatButton],
  templateUrl: './delete-unused-dialog.html',
  styleUrls: ['./scan-all-dialog.scss', './delete-unused-dialog.scss'],
})
export class DeleteUnusedDialog {
  private readonly service = inject(ImagesService);
  private readonly ref =
    inject<MatDialogRef<DeleteUnusedDialog, DeleteUnusedDialogResult>>(MatDialogRef);
  private readonly images = inject<DeleteUnusedDialogData>(MAT_DIALOG_DATA).images;

  readonly namedCount = this.images.filter((i) => i.names.length > 0).length;
  readonly includeNamed = signal(false);
  readonly chosen = computed(() =>
    this.includeNamed() ? this.images : this.images.filter((i) => i.names.length === 0),
  );
  readonly size = computed(() => formatSize(totalSize(this.chosen())));
  readonly state = signal<DeleteUnusedState>({ kind: 'confirm' });
  readonly deleted = signal(0);
  readonly skipped = signal<SkippedImage[]>([]);
  readonly stopping = signal(false);
  protected readonly formatSize = formatSize;

  constructor() {
    inject(DestroyRef).onDestroy(() => this.stopping.set(true));
  }

  label(i: UnusedImage): string {
    return i.names.length > 0 ? i.names.join(', ') : `Untagged ${i.shortId}`;
  }

  close(): void {
    const kind = this.state().kind;
    if (kind === 'deleting') return;
    this.ref.close(kind === 'done' ? 'changed' : undefined);
  }

  /** Stops after the image being deleted now. */
  stop(): void {
    this.stopping.set(true);
  }

  confirm(): void {
    const queue = this.chosen();
    if (this.state().kind !== 'confirm' || queue.length === 0) return;
    // Esc and backdrop clicks would close without the summary; Stop ends it.
    this.ref.disableClose = true;
    this.next(queue, 0);
  }

  private next(queue: UnusedImage[], i: number): void {
    if (i === queue.length || this.stopping()) {
      this.state.set({ kind: 'done', left: queue.length - i, lost: null });
      return;
    }
    this.state.set({ kind: 'deleting', total: queue.length, done: i });
    this.service.remove(queue[i].id).subscribe((r) => {
      switch (r.kind) {
        case 'ok':
        case 'not-found': // went together with an image built on it
          this.deleted.update((n) => n + 1);
          break;
        case 'runtime-down':
          this.state.set({ kind: 'done', left: queue.length - i, lost: 'runtime-down' });
          return;
        case 'failed':
          this.state.set({ kind: 'done', left: queue.length - i, lost: r.reason });
          return;
        default:
          this.skipped.update((s) => [...s, { image: queue[i], why: reason(r) }]);
      }
      this.next(queue, i + 1);
    });
  }
}

function reason(
  r: Extract<RemoveImageResult, { kind: 'in-use' | 'busy' | 'runtime-error' }>,
): string {
  switch (r.kind) {
    case 'in-use':
      return 'a container uses it now';
    case 'busy':
      return 'dctri is scanning, pulling or upgrading it';
    default:
      return r.message;
  }
}
