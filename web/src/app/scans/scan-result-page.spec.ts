import { TestBed } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { Subject, firstValueFrom, of } from 'rxjs';

import { detail, finding, job } from '../core/scans/scans.fixtures';
import { GetScanResult, SCAN_POLL_MS } from '../core/scans/scans.model';
import { ScansService } from '../core/scans/scans.service';
import { ExportMenu } from '../export/export-menu';
import { tableOf } from '../export/report';
import { SEARCH_URL_DEBOUNCE_MS, ScanResultPage } from './scan-result-page';

const ID = '0190a000-0000-7000-8000-000000000001';

const FINDINGS = [
  finding({ vulnerabilityId: 'CVE-2024-6387', severity: 'CRITICAL', pkgName: 'openssh-client' }),
  finding({
    vulnerabilityId: 'CVE-2024-2961',
    severity: 'HIGH',
    pkgName: 'libc6',
    installedVersion: '2.36-9+deb12u4',
    fixedVersion: '2.36-9+deb12u7',
    targets: ['nginx:1.25.3 (debian 12.4)', 'usr/lib/app'],
  }),
  finding({
    vulnerabilityId: 'CVE-2024-5535',
    severity: 'HIGH',
    pkgName: 'libssl3',
    fixedVersion: '',
    primaryUrl: '',
  }),
  finding({
    vulnerabilityId: 'CVE-2011-3374',
    severity: 'LOW',
    pkgName: 'apt',
    fixedVersion: '',
    primaryUrl: 'javascript:alert(1)',
  }),
];
const SUCCEEDED: GetScanResult = {
  kind: 'ok',
  scan: detail({ counts: { critical: 1, high: 2, medium: 0, low: 1, unknown: 0 } }),
  findings: FINDINGS,
};

const exportOf = (h: RouterTestingHarness) =>
  h.fixture.debugElement.query(By.directive(ExportMenu))?.componentInstance as
    ExportMenu | undefined;

describe('ScanResultPage', () => {
  let harness: RouterTestingHarness;
  let el: HTMLElement;
  let router: Router;
  let responses: Subject<GetScanResult>[];
  let get: ReturnType<typeof vi.fn>;
  let log: ReturnType<typeof vi.fn>;

  async function open(url = `/scans/${ID}`) {
    responses = [];
    get = vi.fn(() => {
      const s = new Subject<GetScanResult>();
      responses.push(s);
      return s;
    });
    log = vi.fn(() => of({ kind: 'ok', log: 'trivy output\n' }));
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: 'scans/:id', component: ScanResultPage }]),
        { provide: ScansService, useValue: { get, log } },
      ],
    });
    harness = await RouterTestingHarness.create();
    document.body.appendChild(harness.fixture.nativeElement);
    await harness.navigateByUrl(url, ScanResultPage);
    router = TestBed.inject(Router);
    el = harness.routeNativeElement!;
  }

  afterEach(() => {
    (harness?.fixture.nativeElement as HTMLElement | undefined)?.remove();
    vi.useRealTimers();
  });

  function answer(r: GetScanResult) {
    const s = responses.at(-1)!;
    s.next(r);
    s.complete();
    harness.detectChanges();
    TestBed.tick();
  }
  const text = (sel: string) => el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim();
  const rows = () =>
    [...el.querySelectorAll('tbody tr')].map((tr) =>
      [...tr.querySelectorAll('td')].map((td) => td.textContent?.replace(/\s+/g, ' ').trim()),
    );
  const cves = () => rows().map((r) => r[0]?.replace(' (opens in a new tab)', ''));
  const tile = (label: string) =>
    el.querySelector<HTMLButtonElement>(`button[aria-label^="${label}:"]`)!;
  const radio = (label: string) =>
    [...el.querySelectorAll<HTMLLabelElement>('.seg label')]
      .find((l) => l.textContent?.trim() === label)!
      .querySelector('input')!;
  async function settle() {
    await harness.fixture.whenStable();
    harness.detectChanges();
  }

  it('shows a skeleton while loading and focuses the heading', async () => {
    await open();
    expect(get).toHaveBeenCalledWith(ID);
    expect(el.querySelector('[aria-busy=true]')).not.toBeNull();
    expect(text('h1 .sr-only')).toBe('Loading scan result…');
    expect(document.activeElement).toBe(el.querySelector('h1'));
  });

  describe('a succeeded scan', () => {
    beforeEach(async () => {
      await open();
      answer(SUCCEEDED);
    });

    it('exports the CVEs that match the filters', async () => {
      const menu = exportOf(harness)!;
      expect(menu.note()).toBe('All 4 CVEs');
      tile('High').click();
      await settle();
      expect(menu.note()).toBe('2 of 4 CVEs, as filtered');
      const report = (await firstValueFrom(menu.load()()))!;
      expect(tableOf(report, 'Matching CVEs')?.rows).toHaveLength(2);
      expect(report.facts.at(-1)?.value).toBe('High only (2 of 4 CVEs)');
    });

    it('has nothing to export when no CVE matches the filters', async () => {
      radio('Medium').click();
      await settle();
      expect(exportOf(harness)!.disabled()).toBe(true);
      expect(exportOf(harness)!.note()).toBe('No CVEs match the filters');
    });

    it('renders the tiles, the scan date and the DB date (AC 1)', () => {
      expect(text('h1')).toBe('Scan · nginx:1.25.3');
      expect(text('.crumbs')).toBe('Scans›nginx:1.25.3');
      expect(el.querySelector('.crumbs a')?.getAttribute('href')).toBe('/scans');
      expect(text('.meta')).toMatch(
        /^Scanned 2026-12-0\d \d\d:\d\d · Trivy DB 2026-12-0\d · Trivy 0\.77\.0 · Image aaaaaaaaaaaa$/,
      );
      expect(el.querySelector('.meta a')?.getAttribute('href')).toBe(`/images/${'a'.repeat(64)}`);
      const tiles = [...el.querySelectorAll('button[appSeverityTile]')].map((t) =>
        t.getAttribute('aria-label'),
      );
      expect(tiles).toEqual([
        'Critical: 1 CVE. Show only critical',
        'High: 2 CVEs. Show only high',
        'Medium: 0 CVEs. Show only medium',
        'Low: 1 CVE. Show only low',
        'Unknown: 0 CVEs. Show only unknown',
      ]);
    });

    it('renders rows in API order with the CVE link and "no fix" (AC 2)', () => {
      expect(cves()).toEqual(['CVE-2024-6387', 'CVE-2024-2961', 'CVE-2024-5535', 'CVE-2011-3374']);
      expect(rows()[1]).toEqual([
        'CVE-2024-2961 (opens in a new tab)',
        'HIGH',
        'libc6nginx:1.25.3 (debian 12.4), usr/lib/app',
        '2.36-9+deb12u4',
        '2.36-9+deb12u7',
        "openssh: regreSSHion: RCE in sshd's privsep process",
      ]);
      const link = el.querySelector<HTMLAnchorElement>('tbody tr td.cve a')!;
      expect(link.getAttribute('href')).toBe('https://avd.aquasec.com/nvd/cve-2024-6387');
      expect(link.target).toBe('_blank');
      expect(link.rel).toBe('noopener noreferrer');
      expect(rows()[2][4]).toBe('no fix');
      expect(text('.count')).toBe('Showing 4 of 4 CVEs');
    });

    it('does not link a CVE without a URL or with a javascript: URL', () => {
      const cells = el.querySelectorAll('tbody td.cve');
      expect(cells[2].querySelector('a')).toBeNull();
      expect(cells[2].querySelector('strong')?.textContent).toBe('CVE-2024-5535');
      expect(cells[3].querySelector('a')).toBeNull();
    });

    it('filters by a tile and clears on a second click (AC 3)', async () => {
      tile('High').click();
      await settle();
      expect(cves()).toEqual(['CVE-2024-2961', 'CVE-2024-5535']);
      expect(router.url).toBe(`/scans/${ID}?severity=high`);
      expect(tile('High').getAttribute('aria-pressed')).toBe('true');
      expect(text('.count')).toBe('Showing 2 of 4 CVEs');
      tile('High').click();
      await settle();
      expect(cves()).toHaveLength(4);
      expect(router.url).toBe(`/scans/${ID}`);
    });

    it('keeps the segmented control and the tiles in sync', async () => {
      tile('Low').click();
      await settle();
      expect(radio('Low').checked).toBe(true);
      radio('Critical').click();
      await settle();
      expect(tile('Critical').getAttribute('aria-pressed')).toBe('true');
      expect(tile('Low').getAttribute('aria-pressed')).toBe('false');
      expect(cves()).toEqual(['CVE-2024-6387']);
      radio('All').click();
      await settle();
      expect(cves()).toHaveLength(4);
    });

    it('ignores a zero tile', async () => {
      tile('Medium').click();
      await settle();
      expect(cves()).toHaveLength(4);
      expect(router.url).toBe(`/scans/${ID}`);
    });

    it('Has fix hides rows without a fix and sets fix=1 (AC 3)', async () => {
      const sw = el.querySelector<HTMLButtonElement>('button[role=switch]')!;
      expect(sw.getAttribute('aria-checked')).toBe('false');
      sw.click();
      await settle();
      expect(sw.getAttribute('aria-checked')).toBe('true');
      expect(cves()).toEqual(['CVE-2024-6387', 'CVE-2024-2961']);
      expect(router.url).toBe(`/scans/${ID}?fix=1`);
    });

    it('shows the filtered-empty state and Clear filters resets it', async () => {
      tile('Low').click();
      await settle();
      el.querySelector<HTMLButtonElement>('button[role=switch]')!.click();
      await settle();
      expect(el.querySelector('table')).toBeNull();
      expect(text('.empty h2')).toBe('No CVEs match these filters.');
      expect(text('.count')).toBe('Showing 0 of 4 CVEs');
      expect(el.querySelectorAll('button[appSeverityTile]')).toHaveLength(5);
      el.querySelector<HTMLButtonElement>('button.clear')!.click();
      await settle();
      expect(cves()).toHaveLength(4);
      expect(router.url).toBe(`/scans/${ID}`);
    });
  });

  it('search filters at once and writes q after 300 ms', async () => {
    vi.useFakeTimers();
    await open();
    answer(SUCCEEDED);
    const input = el.querySelector<HTMLInputElement>('input[type=search]')!;
    expect(input.getAttribute('aria-label')).toBe('Search CVE or package');
    input.value = 'LIBSSL';
    input.dispatchEvent(new Event('input'));
    harness.detectChanges();
    expect(cves()).toEqual(['CVE-2024-5535']);
    expect(router.url).toBe(`/scans/${ID}`);
    vi.advanceTimersByTime(SEARCH_URL_DEBOUNCE_MS);
    await vi.runAllTimersAsync();
    expect(router.url).toBe(`/scans/${ID}?q=LIBSSL`);
  });

  it('reads its initial filter from the query', async () => {
    await open(`/scans/${ID}?severity=high&fix=1&q=lib`);
    answer(SUCCEEDED);
    expect(cves()).toEqual(['CVE-2024-2961']);
    expect(tile('High').getAttribute('aria-pressed')).toBe('true');
    expect(el.querySelector<HTMLInputElement>('input[type=search]')!.value).toBe('lib');
  });

  it('shows a pressed zero tile from the URL, with the filtered-empty state', async () => {
    await open(`/scans/${ID}?severity=medium`);
    answer(SUCCEEDED);
    expect(tile('Medium').getAttribute('aria-pressed')).toBe('true');
    expect(text('.empty h2')).toBe('No CVEs match these filters.');
  });

  it('shows "No vulnerabilities found" with all zeros and no table (AC 4)', async () => {
    await open();
    answer({
      kind: 'ok',
      scan: detail({ counts: { critical: 0, high: 0, medium: 0, low: 0, unknown: 0 } }),
      findings: [],
    });
    expect(text('app-banner.clean')).toBe('No vulnerabilities found');
    const tiles = [...el.querySelectorAll('button[appSeverityTile]')];
    expect(tiles).toHaveLength(5);
    expect(tiles.every((t) => t.getAttribute('aria-disabled') === 'true')).toBe(true);
    expect(el.querySelector('table')).toBeNull();
    expect(el.querySelector('.filters')).toBeNull();
  });

  it('shows the error instead of the table for a failed scan (AC 5)', async () => {
    await open();
    answer({
      kind: 'ok',
      scan: detail({
        status: 'failed',
        error: 'No such image: redis:7.2',
        counts: null,
        trivyVersion: '',
        dbUpdatedAt: null,
      }),
      findings: [],
    });
    expect(text('h1')).toBe('Scan · nginx:1.25.3 failed');
    expect(text('app-banner.failed strong')).toBe('Scan failed');
    expect(text('app-scan-error')).toBe('No such image: redis:7.2');
    expect(text('.meta')).toMatch(/^Failed 2026-12-0\d \d\d:\d\d · Image aaaaaaaaaaaa$/);
    expect(el.querySelector('table')).toBeNull();
    expect(el.querySelector('button[appSeverityTile]')).toBeNull();
  });

  it('shows "Trivy DB unknown" without a DB date', async () => {
    await open();
    answer({ ...SUCCEEDED, scan: detail({ dbUpdatedAt: null }) } as GetScanResult);
    expect(text('.meta')).toContain('Trivy DB unknown ·');
  });

  it('shows the 12-character id for an untagged image', async () => {
    await open();
    answer({ ...SUCCEEDED, scan: detail({ imageRef: '' }) } as GetScanResult);
    expect(text('h1')).toBe('Scan · aaaaaaaaaaaa');
  });

  it('polls a running scan, renders the result once it succeeds, then stops', async () => {
    vi.useFakeTimers();
    await open();
    answer({ kind: 'ok', scan: detail({ status: 'running', counts: null }), findings: [] });
    expect(text('h1')).toBe('Scan · nginx:1.25.3 Scanning…');
    expect(text('app-banner.pending')).toBe(
      'This scan hasn’t finished yet. The result appears here as soon as it does.',
    );
    expect(text('.meta')).toMatch(/^Queued .+ · Image aaaaaaaaaaaa$/);
    vi.advanceTimersByTime(SCAN_POLL_MS);
    expect(get).toHaveBeenCalledTimes(2);
    answer({ kind: 'failed', reason: 'server' }); // a failed poll keeps the content
    expect(text('app-banner.pending')).toContain('hasn’t finished yet');
    vi.advanceTimersByTime(SCAN_POLL_MS);
    expect(get).toHaveBeenCalledTimes(3);
    answer(SUCCEEDED);
    expect(cves()).toHaveLength(4);
    vi.advanceTimersByTime(SCAN_POLL_MS * 3);
    expect(get).toHaveBeenCalledTimes(3);
  });

  describe('log', () => {
    const toggle = () => el.querySelector<HTMLButtonElement>('button.log-toggle')!;

    it('is open while running and closes when the result appears', async () => {
      vi.useFakeTimers();
      await open();
      answer({ kind: 'ok', scan: detail({ status: 'running', counts: null }), findings: [] });
      expect(text('app-scan-log pre')).toBe('trivy output');
      expect(toggle().getAttribute('aria-expanded')).toBe('true');
      vi.advanceTimersByTime(SCAN_POLL_MS);
      answer(SUCCEEDED);
      expect(el.querySelector('app-scan-log')).toBeNull();
      expect(toggle().getAttribute('aria-expanded')).toBe('false');
    });

    it('is closed for a finished scan until Scan log is pressed', async () => {
      await open();
      answer(SUCCEEDED);
      expect(log).not.toHaveBeenCalled();
      toggle().click();
      harness.detectChanges();
      expect(log).toHaveBeenCalledWith(ID);
      expect(text('app-scan-log pre')).toBe('trivy output');
      toggle().click();
      harness.detectChanges();
      expect(el.querySelector('app-scan-log')).toBeNull();
    });

    it('opens from a Log link (?log=1) and stays open', async () => {
      await open(`/scans/${ID}?log=1`);
      answer(SUCCEEDED);
      expect(el.querySelector('app-scan-log')).not.toBeNull();
    });

    it('is not offered for a queued scan', async () => {
      await open();
      answer({ kind: 'ok', scan: detail({ status: 'queued', counts: null }), findings: [] });
      expect(toggle()).toBeNull();
    });
  });

  it('shows Queued for a queued scan', async () => {
    await open();
    answer({
      kind: 'ok',
      scan: { ...detail(), ...job(), trivyVersion: '', dbUpdatedAt: null },
      findings: [],
    });
    expect(text('h1')).toBe('Scan · nginx:1.25.3 Queued');
  });

  it('shows the not-found state', async () => {
    await open();
    answer({ kind: 'not-found' });
    expect(text('h1')).toBe('Scan not found');
    expect(text('.crumbs')).toBe('Scans›Not found');
    expect(text('.empty h2')).toBe('This scan doesn’t exist.');
    expect(el.querySelector('.empty a')?.getAttribute('href')).toBe('/scans');
  });

  it('shows the load error and Try again reloads', async () => {
    await open();
    answer({ kind: 'failed', reason: 'server' });
    expect(text('h1')).toBe('Scan');
    expect(text('.load-error')).toContain('Couldn’t load the scan.');
    expect(text('.load-error')).toContain('docker compose logs dctri');
    el.querySelector<HTMLButtonElement>('button.retry')!.click();
    expect(get).toHaveBeenCalledTimes(2);
    answer({ kind: 'failed', reason: 'unreachable' });
    expect(text('.load-error')).toContain('docker compose ps');
    el.querySelector<HTMLButtonElement>('button.retry')!.click();
    answer(SUCCEEDED);
    expect(cves()).toHaveLength(4);
  });

  it('exports a clean scan', async () => {
    await open();
    answer({ kind: 'ok', scan: detail(), findings: [] });
    expect(exportOf(harness)!.disabled()).toBe(false);
    expect(exportOf(harness)!.note()).toBe('No vulnerabilities found');
  });

  it.each(['queued', 'running', 'failed'] as const)('has no Export while %s', async (status) => {
    await open();
    answer({ kind: 'ok', scan: detail({ status, counts: null }), findings: [] });
    expect(exportOf(harness)).toBeUndefined();
  });
});
