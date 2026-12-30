import { ChangeDetectionStrategy, Component, DestroyRef, inject, input } from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MatDialogRef } from '@angular/material/dialog';

import { Banner } from '../banner/banner';
import { BulkDelete } from './bulk-delete';

/** 'changed' once a delete was tried, so the page reloads. undefined: cancelled before. */
export type BulkDeleteResult = 'changed' | undefined;

/**
 * The dialog around a BulkDelete: the caller's own confirmation (projected),
 * then progress with Stop, then what was deleted and what was skipped.
 */
@Component({
  selector: 'app-bulk-delete-frame',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, MatButton],
  templateUrl: './bulk-delete-frame.html',
  styleUrls: ['./bulk-delete.scss', './bulk-delete-frame.scss'],
})
export class BulkDeleteFrame<T> {
  private readonly ref = inject<MatDialogRef<unknown, BulkDeleteResult>>(MatDialogRef);

  readonly run = input.required<BulkDelete<T>>();
  readonly items = input.required<readonly T[]>();
  /** How the summary names an item. */
  readonly label = input.required<(item: T) => string>();
  /** What an item is, singular: "image". */
  readonly noun = input.required<string>();
  readonly titleId = input.required<string>();
  readonly heading = input.required<string>();
  readonly doneHeading = input.required<string>();

  constructor() {
    inject(DestroyRef).onDestroy(() => this.run().stop());
  }

  protected count(n: number): string {
    return `${n} ${this.noun()}${n === 1 ? '' : 's'}`;
  }

  protected close(): void {
    const kind = this.run().state().kind;
    if (kind === 'deleting') return;
    this.ref.close(kind === 'done' ? 'changed' : undefined);
  }

  protected confirm(): void {
    // Esc and backdrop clicks would close without the summary; Stop ends it.
    if (this.run().start(this.items())) this.ref.disableClose = true;
  }
}
