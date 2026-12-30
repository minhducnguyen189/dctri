import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { Subject } from 'rxjs';

import {
  NEWER_ID,
  OLDER_ID,
  compareRow,
  comparison,
  detail,
  group,
  hexId,
} from '../core/scans/scans.fixtures';
import { ScanCompareResult, ScanComparison } from '../core/scans/scans.model';
import { ScansService } from '../core/scans/scans.service';
import { typeSearch } from '../shared/table-search/testing';
import { ScanComparePage, parseGroup } from './scan-compare-page';

@Component({ template: 'stub' })
class Stub {}

const url = (a = OLDER_ID, b = NEWER_ID, extra = '') => `/scans/compare?a=${a}&b=${b}${extra}`;

describe('ScanComparePage', () => {
  let harness: RouterTestingHarness;
  let el: HTMLElement;
  let responses: Subject<ScanCompareResult>[];
  let compare: ReturnType<typeof vi.fn>;

  async function open(to = url()) {
    responses = [];
    compare = vi.fn(() => {
      const s = new Subject<ScanCompareResult>();
      responses.push(s);
      return s;
    });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          { path: 'scans/compare', component: ScanComparePage },
          { path: 'scans/history', component: Stub },
          { path: 'scans/:id', component: Stub },
          { path: 'scans', component: Stub },
        ]),
        { provide: ScansService, useValue: { compare } },
      ],
    });
    harness = await RouterTestingHarness.create();
    document.body.appendChild(harness.fixture.nativeElement);
    await harness.navigateByUrl(to, ScanComparePage);
    el = harness.routeNativeElement!;
  }

  afterEach(() => (harness?.fixture.nativeElement as HTMLElement | undefined)?.remove());

  function answer(r: ScanCompareResult) {
    const s = responses.at(-1)!;
    s.next(r);
    s.complete();
    harness.detectChanges();
  }
  const ok = (c: ScanComparison = comparison()): ScanCompareResult => ({
    kind: 'ok',
    comparison: c,
  });
  const text = (sel: string, root: ParentNode = el) =>
    root.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim();
  const rows = () =>
    [...el.querySelectorAll('.tablewrap tbody tr')].map((tr) =>
      [...tr.querySelectorAll('td')].map((td) => td.textContent?.replace(/\s+/g, ' ').trim()),
    );
  const tabs = () => [...el.querySelectorAll<HTMLButtonElement>('app-compare-group-tabs button')];

  it('asks for both scans, shows a skeleton and focuses the heading', async () => {
    await open();
    expect(compare).toHaveBeenCalledWith(OLDER_ID, NEWER_ID);
    expect(el.querySelector('[aria-busy=true]')).not.toBeNull();
    expect(text('h1 .sr-only')).toBe('Loading comparison…');
    expect(document.activeElement).toBe(el.querySelector('h1'));
  });

  it('shows the older scan left and the newer right, with ref, short id, date and links', async () => {
    await open();
    answer(ok());
    const ends = [...el.querySelectorAll('.end')];
    expect(ends.map((e) => text('.lbl', e))).toEqual(['Older', 'Newer']);
    expect(ends.map((e) => text('.ref', e))).toEqual(['nginx:1.25.3', 'nginx:1.27.3']);
    expect(ends.map((e) => text('code', e))).toEqual(['a'.repeat(12), 'b'.repeat(12)]);
    expect(ends.map((e) => e.querySelector('a')?.getAttribute('href'))).toEqual([
      `/scans/${OLDER_ID}`,
      `/scans/${NEWER_ID}`,
    ]);
    expect(ends[1].querySelector('time')?.getAttribute('datetime')).toBe(
      '2026-12-08T10:20:11.000Z',
    );
    expect(text('.crumbs')).toBe('Scans›nginx›Compare');
    expect(el.querySelector('.crumbs a[href^="/scans/history"]')?.getAttribute('href')).toBe(
      '/scans/history?repo=nginx',
    );
    expect(el.textContent).not.toContain('same image');
  });

  it('notes when both scans are of the same image, and names untagged scans', async () => {
    await open();
    answer(
      ok(
        comparison({
          older: detail({ id: OLDER_ID, imageRef: '', imageId: hexId('a') }),
          newer: detail({ id: NEWER_ID, imageRef: '', imageId: hexId('a') }),
        }),
      ),
    );
    expect(text('.end:last-child .facts')).toContain('· same image');
    expect(text('.end .ref')).toBe('untagged');
    expect(text('.crumbs')).toBe('Scans›Compare');
  });

  it('shows the verdict and three groups, and lists Fixed by default', async () => {
    await open();
    answer(ok());
    expect(tabs().map((c) => c.getAttribute('aria-pressed'))).toEqual(['true', 'false', 'false']);
    expect(text('.sum h2')).toBe(
      'The newer scan has as many CVEs as the older scan, but not the same ones',
    );
    expect(text('.sum .detail')).toBe('1 fixed, 1 added, 1 in both');
    expect(
      [...el.querySelectorAll('app-compare-summary thead th')].map((t) => t.textContent?.trim()),
    ).toEqual(['Severity', 'Older scan nginx:1.25.3', 'Fixed', 'Added', 'Newer scan nginx:1.27.3']);
    expect(
      [...el.querySelectorAll('app-compare-summary tr.total td')].map((t) => t.textContent),
    ).toEqual(['2', '−1', '+1', '2']);
    expect(tabs().map((t) => t.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
      'Fixed in the newer scan 1',
      'Added in the newer scan 1',
      'In both 1',
    ]);
    expect(rows()).toEqual([
      [
        'CVE-2024-6387 (opens in a new tab)',
        'CRITICAL',
        'openssh-client',
        '1:9.2p1-2',
        '—',
        '1:9.2p1-2+deb12u3',
        'regreSSHion',
      ],
    ]);
  });

  it('lists the group in ?group, and falls back to Fixed for an unknown one', async () => {
    await open(url(OLDER_ID, NEWER_ID, '&group=new'));
    answer(ok());
    expect(text('[aria-pressed=true]')).toBe('Added in the newer scan 1');
    expect(rows()[0].slice(2, 6)).toEqual(['libxml2', '—', '2.9.14', 'No fix']);
    expect(parseGroup('bogus')).toBe('fixed');
    expect(parseGroup(null)).toBe('fixed');
  });

  it('writes ?group on a group click with replaceUrl and no new request', async () => {
    await open();
    answer(ok());
    const navigate = vi.spyOn(TestBed.inject(Router), 'navigate');
    tabs()[2].click();
    harness.detectChanges();
    expect(navigate).toHaveBeenCalledWith(
      [],
      expect.objectContaining({
        queryParams: { group: 'still' },
        queryParamsHandling: 'merge',
        replaceUrl: true,
      }),
    );
    await harness.fixture.whenStable();
    harness.detectChanges();
    expect(compare).toHaveBeenCalledTimes(1);
    expect(text('[aria-pressed=true]')).toBe('In both 1');
    expect(tabs()[2].getAttribute('aria-pressed')).toBe('true');
  });

  it('highlights a changed version in Still present and joins several versions', async () => {
    await open(url(OLDER_ID, NEWER_ID, '&group=still'));
    answer(
      ok(
        comparison({
          still: group([
            compareRow({
              vulnerabilityId: 'CVE-A',
              olderVersions: ['3.0.11'],
              newerVersions: ['3.0.15'],
            }),
            compareRow({ vulnerabilityId: 'CVE-B', olderVersions: ['1'], newerVersions: ['1'] }),
            compareRow({
              vulnerabilityId: 'CVE-C',
              olderVersions: ['1', '2'],
              newerVersions: ['1', '2'],
            }),
          ]),
        }),
      ),
    );
    const trs = el.querySelectorAll('.tablewrap tbody tr');
    expect(trs[0].querySelector('.bump')?.textContent?.trim()).toBe('3.0.15');
    expect(trs[0].querySelector('.bump')?.getAttribute('title')).toBe(
      'Package changed; CVE still present',
    );
    expect(trs[1].querySelector('.bump')).toBeNull();
    expect(rows()[2][3]).toBe('1, 2');
    expect(trs[2].querySelector('.bump')).toBeNull();
  });

  it('shows an unsafe CVE link as plain text', async () => {
    await open();
    answer(ok(comparison({ fixed: group([compareRow({ primaryUrl: 'javascript:alert(1)' })]) })));
    expect(el.querySelector('.tablewrap .cve a')).toBeNull();
    expect(text('.tablewrap .cve strong')).toBe('CVE-2024-6387');
  });

  it('says so for an empty Fixed and New when the scans are identical', async () => {
    await open();
    const still = comparison().still;
    answer(ok(comparison({ fixed: group([]), new: group([]), still })));
    expect(text('.sum h2')).toBe('The newer scan has the same 1 CVE as the older scan');
    expect(text('.tbl-none .muted')).toBe(
      'No CVE in the older scan is missing from the newer one.',
    );
    expect(el.querySelector('.tablewrap')).toBeNull();
  });

  describe('invalid', () => {
    for (const [name, to] of [
      ['missing ids', '/scans/compare'],
      ['a malformed id', url(OLDER_ID, 'nope')],
      ['the same id twice', url(OLDER_ID, OLDER_ID)],
    ] as const) {
      it(`shows the invalid state without a request for ${name}`, async () => {
        await open(to);
        expect(compare).not.toHaveBeenCalled();
        expect(text('.empty h2')).toBe('Nothing to compare.');
        expect(el.querySelector('.empty a')?.getAttribute('href')).toBe('/scans');
      });
    }

    it('shows the invalid state when the API rejects the ids', async () => {
      await open();
      answer({ kind: 'invalid' });
      expect(text('.empty h2')).toBe('Nothing to compare.');
    });
  });

  it('shows the not-found state', async () => {
    await open();
    answer({ kind: 'not-found' });
    expect(text('.empty h2')).toBe('One of these scans doesn’t exist.');
  });

  it('shows the not-succeeded state with links to both scans', async () => {
    await open();
    answer({ kind: 'not-succeeded' });
    expect(text('.empty h2')).toBe('Only finished, successful scans can be compared.');
    const links = [...el.querySelectorAll('.empty a')];
    expect(links.map((a) => a.textContent?.trim())).toEqual(['First scan', 'Second scan']);
    expect(links.map((a) => a.getAttribute('href'))).toEqual([
      `/scans/${OLDER_ID}`,
      `/scans/${NEWER_ID}`,
    ]);
  });

  it('shows the error banner and retries', async () => {
    await open();
    answer({ kind: 'failed', reason: 'unreachable' });
    expect(text('app-banner')).toContain('Couldn’t load the comparison.');
    expect(text('app-banner')).toContain('docker compose ps');
    (el.querySelector('.retry') as HTMLButtonElement).click();
    expect(compare).toHaveBeenCalledTimes(2);
    answer({ kind: 'failed', reason: 'server' });
    expect(text('app-banner')).toContain('docker compose logs dctri');
    (el.querySelector('.retry') as HTMLButtonElement).click();
    answer(ok());
    expect(el.querySelector('app-banner')).toBeNull();
    expect(tabs()).toHaveLength(3);
  });

  it('searches CVE, package and title in the chosen group', async () => {
    await open(url(OLDER_ID, NEWER_ID, '&group=still'));
    answer(ok());
    for (const q of ['0727', 'LIBSSL', 'pkcs12']) {
      typeSearch(el, q);
      harness.detectChanges();
      expect(rows()).toHaveLength(1);
    }
    typeSearch(el, 'libxml2');
    harness.detectChanges();
    expect(el.querySelector('.tablewrap')).toBeNull();
    expect(text('.no-match .title')).toBe('No CVEs match “libxml2”.');
    tabs()[1].click();
    harness.detectChanges();
    expect(rows()[0][0]).toContain('CVE-2026-1102'); // the search applies to each group
  });
});
