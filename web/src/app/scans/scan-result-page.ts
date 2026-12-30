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
import { Observable, Subscription, finalize, of } from 'rxjs';

import { imageRouteId } from '../core/images/images.model';
import { pollWhile } from '../core/scans/poll';
import { Finding, ScanDetail, ScanJob, Severity, isActive } from '../core/scans/scans.model';
import { ScansService } from '../core/scans/scans.service';
import { ExportMenu } from '../export/export-menu';
import { Report } from '../export/report';
import { scanReport } from '../export/scan-report';
import { Banner } from '../shared/banner/banner';
import { ScanError } from '../shared/scan-error/scan-error';
import { SEVERITIES } from '../shared/severity-counts/severity-counts';
import { ChipTone, StatusChip } from '../shared/status-chip/status-chip';
import { SearchBox } from '../shared/table-search/search-box';
import {
  FindingsFilter,
  NO_FILTER,
  filterFindings,
  filterParams,
  findingKey,
  isFiltered,
  parseFilter,
} from './findings-filter';
import { safeUrl } from './safe-url';
import { ScanLog } from './scan-log';
import { queuedLabel } from './scan-time';
import { SeverityTile } from './severity-tile';

export type ScanResultState =
  | { kind: 'loading' }
  | { kind: 'ok'; scan: ScanDetail; findings: Finding[] }
  | { kind: 'not-found' }
  | { kind: 'error'; reason: 'server' | 'unreachable' };

/** How long search waits after the last keystroke before writing ?q= to the URL. */
export const SEARCH_URL_DEBOUNCE_MS = 300;

const CHIPS: Partial<Record<ScanJob['status'], { tone: ChipTone; label: string }>> = {
  queued: { tone: 'neutral', label: 'Queued' },
  running: { tone: 'run', label: 'Scanning…' },
  failed: { tone: 'bad', label: 'failed' },
};

/**
 * One scan's result (story 012): a count per severity, the scan and Trivy DB
 * dates, and the CVE table, filtered by severity, "Has fix" and search. The
 * filters live in the URL query. A queued or running scan is polled until it
 * finishes. Reads only the database, so it works with the runtime down.
 */
@Component({
  selector: 'app-scan-result-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    MatButton,
    RouterLink,
    Banner,
    ExportMenu,
    ScanError,
    ScanLog,
    SearchBox,
    StatusChip,
    SeverityTile,
  ],
  templateUrl: './scan-result-page.html',
  styleUrl: './scan-result-page.scss',
})
export class ScanResultPage implements AfterViewInit {
  private readonly scans = inject(ScansService);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly locale = inject(LOCALE_ID);
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');
  private request?: Subscription;
  private searchTimer?: ReturnType<typeof setTimeout>;
  private id = '';

  readonly state = signal<ScanResultState>({ kind: 'loading' });
  readonly filter = signal<FindingsFilter>(parseFilter(this.route.snapshot.queryParamMap));
  private readonly polling = signal(false);

  readonly scan = computed(() => {
    const s = this.state();
    return s.kind === 'ok' ? s.scan : undefined;
  });
  readonly findings = computed(() => {
    const s = this.state();
    return s.kind === 'ok' ? s.findings : [];
  });
  readonly rows = computed(() => filterFindings(this.findings(), this.filter()));
  readonly active = computed(() => isActive(this.scan()));
  readonly tiles = computed(() => {
    const counts = this.scan()?.counts;
    const sev = this.filter().severity;
    return SEVERITIES.map((s) => ({ ...s, n: counts?.[s.key] ?? 0, pressed: s.value === sev }));
  });
  /** What an export contains, for its menu. */
  readonly exportNote = computed(() => {
    const total = this.findings().length;
    const shown = this.rows().length;
    if (total === 0) return 'No vulnerabilities found';
    if (shown === 0) return 'No CVEs match the filters';
    if (isFiltered(this.filter()))
      return `${shown} of ${total} CVE${total === 1 ? '' : 's'}, as filtered`;
    return total === 1 ? '1 CVE' : `All ${total} CVEs`;
  });
  /** The scan as the page shows it: only the CVEs that match the filters. */
  protected readonly exportReport = (): Observable<Report | null> => {
    const s = this.state();
    return of(
      s.kind === 'ok' ? scanReport(s.scan, this.rows(), s.findings.length, this.filter()) : null,
    );
  };
  /** The reader's choice; until then the log is open only while running. */
  private readonly logChoice = signal<boolean | null>(
    this.route.snapshot.queryParamMap.has('log') ? true : null,
  );
  readonly logOpen = computed(() => this.logChoice() ?? this.scan()?.status === 'running');
  readonly title = computed(() => {
    const s = this.scan();
    return s ? s.imageRef || imageRouteId(s.imageId).slice(0, 12) : '';
  });
  readonly chip = computed(() => {
    const s = this.scan();
    return s ? CHIPS[s.status] : undefined;
  });

  protected readonly severities = SEVERITIES;
  protected readonly findingKey = findingKey;
  protected readonly safeUrl = safeUrl;
  protected readonly imageRouteId = imageRouteId;
  protected readonly shortId = (id: string) => imageRouteId(id).slice(0, 12);

  constructor() {
    this.route.paramMap.pipe(takeUntilDestroyed()).subscribe((p) => {
      this.id = p.get('id') ?? '';
      this.request?.unsubscribe();
      this.state.set({ kind: 'loading' });
      this.load();
    });
    pollWhile(this.active, () => this.load());
    inject(DestroyRef).onDestroy(() => {
      this.request?.unsubscribe();
      clearTimeout(this.searchTimer);
    });
  }

  /** Move focus to the page heading after navigation, as the other pages do. */
  ngAfterViewInit(): void {
    this.heading().nativeElement.focus();
  }

  /** Load the scan. A poll keeps the current content on screen until the answer arrives. */
  load(): void {
    if (this.polling()) return;
    this.request?.unsubscribe();
    const showing = this.state().kind === 'ok';
    if (showing) this.polling.set(true);
    else this.state.set({ kind: 'loading' });
    this.request = this.scans
      .get(this.id)
      .pipe(finalize(() => this.polling.set(false)))
      .subscribe((r) => {
        if (r.kind === 'ok') this.state.set({ kind: 'ok', scan: r.scan, findings: r.findings });
        // A failed poll keeps the content on screen; the next poll tries again.
        else if (this.state().kind === 'ok') return;
        else if (r.kind === 'not-found') this.state.set({ kind: 'not-found' });
        else this.state.set({ kind: 'error', reason: r.reason });
      });
  }

  toggleLog(): void {
    this.logChoice.set(!this.logOpen());
  }

  /** A tile: show only that severity, or all again when it is already shown. */
  toggleSeverity(sev: Severity): void {
    this.setSeverity(this.filter().severity === sev ? null : sev);
  }

  setSeverity(sev: Severity | null): void {
    this.apply({ ...this.filter(), severity: sev });
  }

  toggleFix(): void {
    this.apply({ ...this.filter(), hasFix: !this.filter().hasFix });
  }

  /** Search filters at once and writes ?q= once typing stops. */
  setQuery(q: string): void {
    this.filter.update((f) => ({ ...f, q }));
    clearTimeout(this.searchTimer);
    this.searchTimer = setTimeout(() => this.writeUrl(), SEARCH_URL_DEBOUNCE_MS);
  }

  clearFilters(): void {
    this.apply(NO_FILTER);
  }

  private apply(f: FindingsFilter): void {
    this.filter.set(f);
    clearTimeout(this.searchTimer);
    this.writeUrl();
  }

  private writeUrl(): void {
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams: filterParams(this.filter()),
      replaceUrl: true,
    });
  }

  /** "2026-12-07 10:15", local time. */
  dateTime(iso: string | null): string {
    return iso ? formatDate(iso, 'yyyy-MM-dd HH:mm', this.locale) : '';
  }

  /** "2026-12-06", local time. */
  date(iso: string): string {
    return formatDate(iso, 'yyyy-MM-dd', this.locale);
  }

  queued(s: ScanDetail): string {
    return queuedLabel(s.queuedAt, new Date());
  }

  targets(f: Finding): string {
    return f.targets.join(', ');
  }
}
