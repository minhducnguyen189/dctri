import { signal } from '@angular/core';
import { Observable } from 'rxjs';

export type LostReason = 'runtime-down' | 'server' | 'unreachable';

/** What came of one item: gone, refused (the rest carry on), or no point in going on. */
export type DeleteOutcome =
  { kind: 'deleted' } | { kind: 'skipped'; why: string } | { kind: 'lost'; reason: LostReason };

export type BulkDeleteState =
  | { kind: 'confirm' }
  | { kind: 'deleting'; total: number; done: number }
  /** left: items not tried, after Stop or once the server or engine was lost. */
  | { kind: 'done'; left: number; lost: LostReason | null };

/**
 * Deletes items one request at a time, so one refusal doesn't stop the rest
 * and a long cleanup can't time out.
 */
export class BulkDelete<T> {
  readonly state = signal<BulkDeleteState>({ kind: 'confirm' });
  readonly deleted = signal(0);
  readonly skipped = signal<readonly { item: T; why: string }[]>([]);
  readonly stopping = signal(false);

  constructor(private readonly remove: (item: T) => Observable<DeleteOutcome>) {}

  /** False when there is nothing to delete or it already started. */
  start(items: readonly T[]): boolean {
    if (this.state().kind !== 'confirm' || items.length === 0) return false;
    this.next(items, 0);
    return true;
  }

  /** Stops after the item being deleted now. */
  stop(): void {
    this.stopping.set(true);
  }

  private next(items: readonly T[], i: number): void {
    if (i === items.length || this.stopping()) {
      this.state.set({ kind: 'done', left: items.length - i, lost: null });
      return;
    }
    this.state.set({ kind: 'deleting', total: items.length, done: i });
    this.remove(items[i]).subscribe((r) => {
      switch (r.kind) {
        case 'deleted':
          this.deleted.update((n) => n + 1);
          break;
        case 'skipped':
          this.skipped.update((s) => [...s, { item: items[i], why: r.why }]);
          break;
        case 'lost':
          this.state.set({ kind: 'done', left: items.length - i, lost: r.reason });
          return;
      }
      this.next(items, i + 1);
    });
  }
}
