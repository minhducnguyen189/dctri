import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { Router } from '@angular/router';
import { Subscription } from 'rxjs';

import { imageRouteId } from '../core/images/images.model';
import { PullService } from '../core/pulls/pull.service';
import { PullJob, isPullActive } from '../core/pulls/pulls.model';
import { pollWhile } from '../core/scans/poll';
import { Banner } from '../shared/banner/banner';
import {
  canRetryPull,
  errorLead,
  progressLine,
  pullAnnouncement,
  pullPercent,
  pulledHeadline,
  scanLine,
} from './pull-messages';

export interface PullDialogData {
  /** "nginx:1.27.3": the tag to pull. */
  ref: string;
  /** "Docker Hub"; the host for other registries. */
  registry: string;
  /** A pull to show: opening from a tag row's chip skips the confirm step. */
  job?: PullJob;
}

/** The last state of the pull the dialog showed; undefined when none started. */
export type PullDialogResult = PullJob | undefined;

export type PullDialogState =
  | { kind: 'confirm'; problem: 'invalid' | 'server' | 'unreachable' | null }
  | { kind: 'starting' }
  | { kind: 'tracking'; job: PullJob }
  /** GET answered 404: dctri restarted, or the job aged out. */
  | { kind: 'lost'; last: PullJob };

/**
 * "Pull nginx" (story 020): confirm with "Scan after pull", then progress,
 * then succeeded / up to date / the registry's error. Closing it never
 * cancels the pull, which runs on the server.
 */
@Component({
  selector: 'app-pull-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, MatButton],
  templateUrl: './pull-dialog.html',
  styleUrl: './pull-dialog.scss',
})
export class PullDialog {
  private readonly pulls = inject(PullService);
  private readonly router = inject(Router);
  private readonly ref = inject<MatDialogRef<PullDialog, PullDialogResult>>(MatDialogRef);
  readonly data = inject<PullDialogData>(MAT_DIALOG_DATA);
  private poll?: Subscription;

  readonly repository = this.data.ref.slice(0, this.data.ref.lastIndexOf(':'));
  readonly tag = this.data.ref.slice(this.data.ref.lastIndexOf(':') + 1);
  readonly scanAfter = signal(this.data.job?.scanAfter ?? true);
  readonly state = signal<PullDialogState>(
    this.data.job ? { kind: 'tracking', job: this.data.job } : { kind: 'confirm', problem: null },
  );

  readonly job = computed(() => {
    const s = this.state();
    return s.kind === 'tracking' ? s.job : null;
  });
  readonly running = computed(() => isPullActive(this.job()));
  readonly line = computed(() => {
    const j = this.job();
    return j ? progressLine(j) : '';
  });
  readonly percent = computed(() => {
    const j = this.job();
    return j ? pullPercent(j) : null;
  });
  readonly announcement = computed(() => {
    const j = this.job();
    return j ? pullAnnouncement(j) : '';
  });

  protected readonly errorLead = errorLead;
  protected readonly canRetry = canRetryPull;
  protected readonly pulledHeadline = pulledHeadline;
  protected readonly scanLine = scanLine;

  constructor() {
    pollWhile(this.running, () => this.refresh());
  }

  toggleScan(checked: boolean): void {
    if (this.state().kind === 'confirm') this.scanAfter.set(checked);
  }

  pull(): void {
    if (this.state().kind === 'starting') return;
    this.state.set({ kind: 'starting' });
    this.pulls.start(this.data.ref, this.scanAfter()).subscribe((r) => {
      if (r.kind === 'ok') {
        this.scanAfter.set(r.job.scanAfter);
        this.state.set({ kind: 'tracking', job: r.job });
      } else {
        this.state.set({ kind: 'confirm', problem: r.kind === 'invalid' ? 'invalid' : r.reason });
      }
    });
  }

  /** Try again / Pull again: a new job for the same tag, keeping the checkbox. */
  again(): void {
    this.pull();
  }

  openImage(): void {
    const id = this.job()?.imageId;
    if (!id) return;
    this.close();
    void this.router.navigate(['/images', imageRouteId(id)]);
  }

  close(): void {
    const s = this.state();
    this.poll?.unsubscribe();
    this.ref.close(s.kind === 'tracking' ? s.job : s.kind === 'lost' ? s.last : undefined);
  }

  private refresh(): void {
    const s = this.state();
    if (s.kind !== 'tracking' || this.poll) return;
    this.poll = this.pulls.get(s.job.id).subscribe((r) => {
      this.poll = undefined;
      const cur = this.state();
      if (cur.kind !== 'tracking' || cur.job.id !== s.job.id) return;
      if (r.kind === 'ok') this.state.set({ kind: 'tracking', job: r.job });
      else if (r.kind === 'gone') this.state.set({ kind: 'lost', last: cur.job });
      // A failed poll keeps the last state; the next tick tries again.
    });
  }
}
