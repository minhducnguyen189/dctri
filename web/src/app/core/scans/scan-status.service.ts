import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, Subscription, finalize, tap } from 'rxjs';

import { AuthService } from '../auth/auth.service';
import { pollWhile } from './poll';
import { EnqueueResult, ScanJob, isActive } from './scans.model';
import { ScansService } from './scans.service';

/**
 * Each image's newest scan job, kept current while any job is queued or
 * running (story 011), and each image's newest succeeded job, whose counts
 * the Images page summarises (story 013). scan() queues jobs and shows them
 * at once, before the next poll; it leaves succeeded() alone, since a new
 * queued job doesn't change the last success.
 */
@Injectable({ providedIn: 'root' })
export class ScanStatusService {
  private readonly auth = inject(AuthService);
  private readonly scans = inject(ScansService);
  private readonly _latest = signal<ReadonlyMap<string, ScanJob>>(new Map());
  private readonly _succeeded = signal<ReadonlyMap<string, ScanJob>>(new Map());
  private loading = false;
  private request?: Subscription;

  /** Newest job per image id. */
  readonly latest = this._latest.asReadonly();
  /** Newest succeeded job per image id. */
  readonly succeeded = this._succeeded.asReadonly();
  readonly anyActive = computed(() => [...this._latest().values()].some((j) => isActive(j)));

  constructor() {
    // This service outlives the pages: signed out, every poll would be a 401.
    pollWhile(
      computed(() => this.anyActive() && this.auth.user() !== null),
      () => this.load(),
    );
  }

  /**
   * GET /api/scans/latest, unless a load is already in flight. A failed load
   * keeps the last map: the data is only stale until the next tick.
   */
  load(): void {
    if (this.loading) return;
    this.loading = true;
    this.request = this.scans
      .latest()
      .pipe(finalize(() => (this.loading = false)))
      .subscribe((r) => {
        if (r.kind !== 'ok') return;
        this._latest.set(byImage(r.scans));
        this._succeeded.set(byImage(r.succeeded));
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
        // An answer from before these jobs existed would drop them again, and
        // with them the polling.
        if (this.loading) {
          this.request?.unsubscribe();
          this.load();
        }
      }),
    );
  }
}

function byImage(jobs: ScanJob[]): ReadonlyMap<string, ScanJob> {
  return new Map(jobs.map((j) => [j.imageId, j]));
}
