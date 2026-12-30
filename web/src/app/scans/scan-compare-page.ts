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
  bumped,
  isScanId,
} from '../core/scans/scans.model';
import { ScansService } from '../core/scans/scans.service';
import { Banner } from '../shared/banner/banner';
import { matchesQuery } from '../shared/table-search/matches-query';
import { TableSearch } from '../shared/table-search/table-search';
import { CompareGroupTabs } from './compare-group-tabs';
import { CompareHeadline, CompareSummary, compareVerdict } from './compare-summary';
import { safeUrl } from './safe-url';

export type ScanCompareState =
  | { kind: 'loading' }
  | { kind: 'ok'; comparison: ScanComparison }
  | { kind: 'invalid' }
  | { kind: 'not-found' }
  | { kind: 'not-succeeded' }
  | { kind: 'error'; reason: 'server' | 'unreachable' };

const GROUP_KEYS: readonly CompareGroupKey[] = ['fixed', 'new', 'still'];

const LABELS: Readonly<Record<CompareGroupKey, string>> = {
  fixed: 'Fixed in the newer scan',
  new: 'Added in the newer scan',
  still: 'In both',
};

const EMPTY: Readonly<Record<CompareGroupKey, string>> = {
  fixed: 'No CVE in the older scan is missing from the newer one.',
  new: 'No CVE in the newer scan is missing from the older one.',
  still: 'No CVE is in both scans.',
};

/** ?group=… as a group key; anything else is Fixed. */
export function parseGroup(v: string | null): CompareGroupKey {
  return GROUP_KEYS.includes(v as CompareGroupKey) ? (v as CompareGroupKey) : 'fixed';
}

/**
 * Compare two scans (/scans/compare?a=…&b=…&group=…, story 015): the older
 * scan on the left whatever the URL order, the verdict with the counts before
 * and after per severity, and a table of the chosen group (fixed, added, in both).
 * Everything comes from the URL, so a reload or a shared link renders the
 * same comparison. Reads only the database, so it works with the runtime down.
 */
@Component({
  selector: 'app-scan-compare-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    MatButton,
    RouterLink,
    Banner,
    CompareHeadline,
    CompareSummary,
    CompareGroupTabs,
    TableSearch,
  ],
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
  /** Every row of the chosen group, and those that match the search. */
  readonly groupRows = computed(() => this.comparison()?.[this.group()].rows ?? []);
  readonly query = signal('');
  readonly rows = computed(() =>
    this.groupRows().filter((r) =>
      matchesQuery(this.query(), r.vulnerabilityId, r.pkgName, r.title),
    ),
  );
  readonly emptyText = computed(() => EMPTY[this.group()]);
  readonly verdict = computed(() => {
    const c = this.comparison();
    return (
      c &&
      compareVerdict(
        { fixed: c.fixed.counts, new: c.new.counts, still: c.still.counts },
        'the older scan',
        'the newer scan',
        true,
      )
    );
  });
  readonly sameImage = computed(() => {
    const c = this.comparison();
    return !!c && c.older.imageId === c.newer.imageId;
  });
  /** The breadcrumb's repository: the newer scan's; '' when it is untagged. */
  readonly repo = computed(() => repositoryOf(this.comparison()?.newer.imageRef ?? ''));

  protected readonly labels = LABELS;
  protected readonly bumped = bumped;
  /** "quay.io/keycloak/keycloak:26.8" → "keycloak:26.8"; the full reference is above. */
  protected readonly shortRef = (ref: string) => ref.slice(ref.lastIndexOf('/') + 1) || 'untagged';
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
      this.query.set('');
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

  /** A group button: list that group, keeping the choice in the URL. */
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
