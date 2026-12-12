import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, finalize, tap } from 'rxjs';

import { pollWhile } from './poll';
import { EnqueueResult, ScanJob, isActive } from './scans.model';
import { ScansService } from './scans.service';

/**
 * Each image's newest scan job, kept current while any job is queued or
 * running (story 011). The Images page reads latest(); scan() queues jobs
 * and shows them at once, before the next poll.
 */
@Injectable({ providedIn: 'root' })
export class ScanStatusService {
  private readonly scans = inject(ScansService);
  private readonly _latest = signal<ReadonlyMap<string, ScanJob>>(new Map());
  private loading = false;

  /** Newest job per image id. */
  readonly latest = this._latest.asReadonly();
  readonly anyActive = computed(() => [...this._latest().values()].some((j) => isActive(j)));

  constructor() {
    pollWhile(this.anyActive, () => this.load());
  }

  /**
   * GET /api/scans/latest, unless a load is already in flight. A failed load
   * keeps the last map: the data is only stale until the next tick.
   */
  load(): void {
    if (this.loading) return;
    this.loading = true;
    this.scans
      .latest()
      .pipe(finalize(() => (this.loading = false)))
      .subscribe((r) => {
        if (r.kind === 'ok') this._latest.set(new Map(r.scans.map((j) => [j.imageId, j])));
      });
  }

  /** POST /api/scans, then merge the returned jobs so rows show Queued at once. */
  scan(imageIds: string[]): Observable<EnqueueResult> {
    return this.scans.enqueue(imageIds).pipe(
      tap((r) => {
        if (r.kind !== 'ok' || r.jobs.length === 0) return;
        const next = new Map(this._latest());
        for (const { created: _, ...job } of r.jobs) next.set(job.imageId, job);
        this._latest.set(next);
      }),
    );
  }
}
