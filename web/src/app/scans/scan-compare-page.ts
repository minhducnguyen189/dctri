import { formatDate } from '@angular/common';
import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  LOCALE_ID,
  computed,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { MatButton } from '@angular/material/button';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Subscription } from 'rxjs';

import { imageRouteId } from '../core/images/images.model';
import { repositoryOf } from '../core/scans/repository';
import {
  CompareGroupKey,
  CompareRow,
  ScanComparison,
  ScanDetail,
  isScanId,
} from '../core/scans/scans.model';
import { ScansService } from '../core/scans/scans.service';
import { Banner } from '../shared/banner/banner';
import { COMPARE_GROUPS, CompareGroupCard } from './compare-group-card';
import { safeUrl } from './safe-url';

export type ScanCompareState =
  | { kind: 'loading' }
  | { kind: 'ok'; comparison: ScanComparison }
  | { kind: 'invalid' }
  | { kind: 'not-found' }
  | { kind: 'not-succeeded' }
  | { kind: 'error'; reason: 'server' | 'unreachable' };

const GROUP_KEYS: readonly CompareGroupKey[] = ['fixed', 'new', 'still'];

/** ?group=… as a group key; anything else is Fixed. */
export function parseGroup(v: string | null): CompareGroupKey {
  return GROUP_KEYS.includes(v as CompareGroupKey) ? (v as CompareGroupKey) : 'fixed';
}

/**
 * Compare two scans (/scans/compare?a=…&b=…&group=…, story 015): the older
 * scan on the left whatever the URL order, three group cards (Fixed, New,
 * Still present) with counts per severity, and a table of the chosen group.
 * Everything comes from the URL, so a reload or a shared link renders the
 * same comparison. Reads only the database, so it works with the runtime down.
 */
@Component({
  selector: 'app-scan-compare-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButton, RouterLink, Banner, CompareGroupCard],
  templateUrl: './scan-compare-page.html',
  styleUrl: './scan-compare-page.scss',
})
export class ScanComparePage implements AfterViewInit {
  private readonly scans = inject(ScansService);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly locale = inject(LOCALE_ID);
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');
  private request?: Subscription;

  readonly ids = signal({ a: '', b: '' });
  readonly group = signal<CompareGroupKey>('fixed');
  readonly state = signal<ScanCompareState>({ kind: 'loading' });

  readonly comparison = computed(() => {
    const s = this.state();
    return s.kind === 'ok' ? s.comparison : undefined;
  });
  readonly rows = computed(() => this.comparison()?.[this.group()].rows ?? []);
  readonly groupInfo = computed(() => COMPARE_GROUPS[this.group()]);
  readonly sameImage = computed(() => {
    const c = this.comparison();
    return !!c && c.older.imageId === c.newer.imageId;
  });
  /** The breadcrumb's repository: the newer scan's; '' when it is untagged. */
  readonly repo = computed(() => repositoryOf(this.comparison()?.newer.imageRef ?? ''));

  protected readonly groupKeys = GROUP_KEYS;
  protected readonly safeUrl = safeUrl;
  protected readonly shortId = (id: string) => imageRouteId(id).slice(0, 12);

  constructor() {
    this.route.queryParamMap.pipe(takeUntilDestroyed()).subscribe((p) => {
      this.group.set(parseGroup(p.get('group')));
      const ids = { a: p.get('a') ?? '', b: p.get('b') ?? '' };
      const cur = this.ids();
      // A change of group alone only switches the table.
      if (ids.a === cur.a && ids.b === cur.b && this.state().kind !== 'loading') return;
      this.ids.set(ids);
      this.load();
    });
    inject(DestroyRef).onDestroy(() => this.request?.unsubscribe());
  }

  /** Move focus to the page heading after navigation, as the other pages do. */
  ngAfterViewInit(): void {
    this.heading().nativeElement.focus();
  }

  load(): void {
    this.request?.unsubscribe();
    const { a, b } = this.ids();
    if (!isScanId(a) || !isScanId(b) || a.toLowerCase() === b.toLowerCase()) {
      this.state.set({ kind: 'invalid' });
      return;
    }
    this.state.set({ kind: 'loading' });
    this.request = this.scans.compare(a, b).subscribe((r) => {
      switch (r.kind) {
        case 'ok':
          this.state.set({ kind: 'ok', comparison: r.comparison });
          break;
        case 'failed':
          this.state.set({ kind: 'error', reason: r.reason });
          break;
        default:
          this.state.set({ kind: r.kind });
      }
    });
  }

  /** A group card: list that group, keeping the choice in the URL. */
  selectGroup(k: CompareGroupKey): void {
    this.group.set(k);
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams: { group: k },
      queryParamsHandling: 'merge',
      replaceUrl: true,
    });
  }

  /** "2026-12-07 10:15", local time. */
  dateTime(iso: string | null): string {
    return iso ? formatDate(iso, 'yyyy-MM-dd HH:mm', this.locale) : '';
  }

  /** "2026-12-07 10:15:02", local time: the hover title. */
  fullDateTime(iso: string | null): string {
    return iso ? formatDate(iso, 'yyyy-MM-dd HH:mm:ss', this.locale) : '';
  }

  versions(v: string[]): string {
    return v.join(', ');
  }

  /** A still-present row whose package versions changed between the scans. */
  bumped(r: CompareRow): boolean {
    return (
      r.olderVersions.length > 0 &&
      r.newerVersions.length > 0 &&
      r.olderVersions.join('\n') !== r.newerVersions.join('\n')
    );
  }

  rowKey(r: CompareRow): string {
    return `${r.vulnerabilityId}\n${r.pkgName}`;
  }

  /** The ends' scan for the template. */
  ends(c: ScanComparison): { label: string; scan: ScanDetail }[] {
    return [
      { label: 'Older', scan: c.older },
      { label: 'Newer', scan: c.newer },
    ];
  }
}
