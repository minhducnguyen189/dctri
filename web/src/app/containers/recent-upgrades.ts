import { DatePipe } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { MatButton } from '@angular/material/button';

import { Upgrade } from '../core/upgrades/upgrades.model';
import { UpgradesService } from '../core/upgrades/upgrades.service';
import { displayUsername } from '../shared/display-username';
import { StatusChip } from '../shared/status-chip/status-chip';
import { matchesQuery } from '../shared/table-search/matches-query';
import { TableSearch } from '../shared/table-search/table-search';
import { failureText, upgradeChip } from './upgrade-messages';

type LogState = { kind: 'loading' } | { kind: 'ok'; text: string } | { kind: 'failed' };

/**
 * The newest upgrades, under the containers table (story 021, AC 6, AC 7).
 * Hidden until there is one. A failed one says why, and loads its container's
 * last log lines when that is first opened.
 */
@Component({
  selector: 'app-recent-upgrades',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [DatePipe, MatButton, StatusChip, TableSearch],
  templateUrl: './recent-upgrades.html',
  styleUrl: './recent-upgrades.scss',
})
export class RecentUpgrades {
  private readonly service = inject(UpgradesService);
  private readonly destroyed = inject(DestroyRef);

  readonly upgrades = input.required<readonly Upgrade[]>();
  /** The list couldn't be loaded, and there are no earlier rows to show. */
  readonly failed = input(false);
  readonly retry = output<void>();

  readonly query = signal('');
  readonly rows = computed(() =>
    this.upgrades().filter((u) =>
      matchesQuery(
        this.query(),
        u.containerName,
        u.oldImage,
        u.newImage,
        upgradeChip(u).label,
        displayUsername(u.triggeredBy),
      ),
    ),
  );

  /** Log lines by upgrade id, once asked for. */
  readonly logs = signal<Readonly<Record<string, LogState>>>({});

  protected readonly chip = upgradeChip;
  protected readonly failureText = failureText;
  protected readonly displayUsername = displayUsername;

  hasFailed(u: Upgrade): boolean {
    return u.status === 'rolled_back' || u.status === 'rollback_failed';
  }

  opened(u: Upgrade, open: boolean): void {
    if (!open || !u.hasLog) return;
    const known = this.logs()[u.id];
    if (known && known.kind !== 'failed') return;
    this.setLog(u.id, { kind: 'loading' });
    this.service
      .get(u.id)
      .pipe(takeUntilDestroyed(this.destroyed))
      .subscribe((r) =>
        this.setLog(
          u.id,
          r.kind === 'ok' ? { kind: 'ok', text: r.upgrade.logTail } : { kind: 'failed' },
        ),
      );
  }

  private setLog(id: string, s: LogState): void {
    this.logs.update((l) => ({ ...l, [id]: s }));
  }
}
