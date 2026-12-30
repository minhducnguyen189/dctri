import { TestBed } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { provideRouter } from '@angular/router';
import { Observable, Subject, firstValueFrom, of } from 'rxjs';

import {
  CANDIDATE_SCAN,
  CURRENT_SCAN,
  evaluation,
  group,
  row,
  succeeded,
} from '../core/evaluations/evaluations.fixtures';
import { EvaluationService } from '../core/evaluations/evaluation.service';
import { Evaluation, GetEvaluationResult } from '../core/evaluations/evaluations.model';
import { ExportMenu } from '../export/export-menu';
import { typeSearch } from '../shared/table-search/testing';
import { EvaluationPanel } from './evaluation-panel';

describe('EvaluationPanel', () => {
  const now = new Date('2026-12-20T10:23:40.000Z');

  let getAll: ReturnType<typeof vi.fn<(id: string) => Observable<GetEvaluationResult>>>;

  function render(e: Evaluation, stale = false) {
    getAll = vi.fn(() => of({ kind: 'ok', evaluation: e }));
    TestBed.configureTestingModule({
      providers: [provideRouter([]), { provide: EvaluationService, useValue: { getAll } }],
    });
    const f = TestBed.createComponent(EvaluationPanel);
    f.componentRef.setInput('evaluation', e);
    f.componentRef.setInput('now', now);
    f.componentRef.setInput('stale', stale);
    f.detectChanges();
    return f;
  }
  const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim();

  it('shows the step line, a determinate bar and the stepper while pulling', () => {
    const f = render(
      evaluation({
        status: 'running',
        step: 'pull',
        currentScanReused: true,
        progress: { current: 112_000_000, total: 187_000_000, layers: 7, layersDone: 3 },
      }),
    );
    const el = f.nativeElement as HTMLElement;
    expect(text(el.querySelector('h2'))).toBe('Evaluating 1.27.3');
    expect(text(el.querySelector('.line'))).toBe(
      'Step 2 of 3 · Pulling nginx:1.27.3 — 112 MB of 187 MB',
    );
    const bar = el.querySelector('[role=progressbar]')!;
    expect(bar.getAttribute('aria-valuenow')).toBe('60');
    const steps = [...el.querySelectorAll('ol.steps li')];
    expect(steps.map((s) => s.className)).toEqual(['done', 'now', 'pending']);
    expect(steps[1].getAttribute('aria-current')).toBe('step');
    expect(text(el.querySelector('[role=status]'))).toBe('Step 2 of 3: pulling nginx:1.27.3');
  });

  it('shows the waiting line while queued, with no progressbar', () => {
    const el = render(evaluation({ blockedBy: '1.25.5' })).nativeElement as HTMLElement;
    expect(text(el.querySelector('.line'))).toBe('Waiting for the evaluation of 1.25.5 to finish');
    expect(el.querySelector('[role=progressbar]')).toBeNull();
  });

  it('shows the result: verdict, before and after, and the pressed group rows', () => {
    const f = render(succeeded());
    const el = f.nativeElement as HTMLElement;
    expect(text(el.querySelector('h2'))).toBe('1.27.3 has 108 fewer CVEs than 1.25.3');
    expect(text(el.querySelector('.detail'))).toBe('110 fixed, 2 added, 49 in both');
    expect([...el.querySelectorAll('app-compare-summary tr.total td')].map(text)).toEqual([
      '159',
      '−110',
      '+2',
      '51',
    ]);
    expect(text(el.querySelector('.meta'))).toBe(
      'Pulled 187 MB · evaluated 2 min ago · Trivy DB 2026-12-19 on both scans',
    );
    const tabs = [...el.querySelectorAll<HTMLButtonElement>('app-compare-group-tabs button')];
    expect(tabs.map(text)).toEqual(['Fixed in 1.27.3 110', 'Added by 1.27.3 2', 'In both 49']);
    expect(tabs.map((c) => c.getAttribute('aria-pressed'))).toEqual(['true', 'false', 'false']);
    expect(el.querySelectorAll('.rows tbody tr').length).toBe(2);
    expect(text(el.querySelector('.rows th:last-child'))).toBe('Package in 1.25.3');
    expect(text(el.querySelector('.foot .muted'))).toBe('Showing the 2 most severe of 110');
    expect(text(el.querySelector('.foot a'))).toBe('View all 110');
    const link = el.querySelector<HTMLAnchorElement>('.foot a')!;
    expect(link.getAttribute('href')).toBe(
      `/scans/compare?a=${CURRENT_SCAN}&b=${CANDIDATE_SCAN}&group=fixed`,
    );

    tabs[1].click();
    f.detectChanges();
    expect(el.querySelectorAll('.rows tbody tr').length).toBe(1);
    expect(text(el.querySelector('.rows .cve'))).toContain('CVE-2026-1102');
    expect(text(el.querySelector('.rows th:last-child'))).toBe('Package in 1.27.3');
    expect(link.getAttribute('href')).toContain('&group=new');
  });

  it('shows old and new versions in both, and says when a group is empty', () => {
    const done = succeeded();
    const still = done.wouldFix!.rows[0];
    const f = render(
      succeeded({
        wouldIntroduce: {
          total: 0,
          rows: [],
          counts: { critical: 0, high: 0, medium: 0, low: 0, unknown: 0 },
        },
        stillPresent: {
          ...done.stillPresent!,
          rows: [{ ...still, olderVersions: ['1.0'], newerVersions: ['1.1'] }],
        },
      }),
    );
    const el = f.nativeElement as HTMLElement;
    const tabs = el.querySelectorAll<HTMLButtonElement>('app-compare-group-tabs button');
    tabs[2].click();
    f.detectChanges();
    expect([...el.querySelectorAll('.rows .ver code')].map(text)).toEqual(['1.0', '1.1']);
    tabs[1].click();
    f.detectChanges();
    expect(el.querySelector('.rows')).toBeNull();
    expect(text(el.querySelector('.none'))).toBe('1.27.3 doesn’t add any CVE.');
  });

  it('says the results are gone when a compared scan was deleted', () => {
    const el = render(
      succeeded({ currentScanId: null, wouldFix: null, wouldIntroduce: null, stillPresent: null }),
    ).nativeElement as HTMLElement;
    expect(text(el.querySelector('.lost'))).toBe(
      'Results no longer available: a scan this evaluation compared was deleted. Re-evaluate to compare again.',
    );
    expect(text(el.querySelector('[role=status]'))).toBe('Results no longer available');
    expect(text(el.querySelector('h2'))).toBe('1.25.3 to 1.27.3');
    expect(el.querySelector('app-compare-summary')).toBeNull();
  });

  it('emits Re-evaluate and Close', () => {
    const f = render(succeeded());
    const got: string[] = [];
    f.componentInstance.reevaluate.subscribe((t) => got.push(`re:${t}`));
    f.componentInstance.closed.subscribe(() => got.push('close'));
    const buttons = [
      ...(f.nativeElement as HTMLElement).querySelectorAll<HTMLButtonElement>('.acts > button'),
    ];
    buttons.forEach((b) => b.click());
    expect(got).toEqual(['re:1.27.3', 'close']);
  });

  it('shows a pull failure with Try again and Dismiss, and no scan link', () => {
    const f = render(
      evaluation({
        status: 'failed',
        step: 'pull',
        currentScanId: CURRENT_SCAN,
        error: { code: 'not_found', message: 'manifest unknown' },
      }),
    );
    const el = f.nativeElement as HTMLElement;
    const alert = el.querySelector('[role=alert]')!;
    expect(text(alert)).toContain(
      'Evaluation of 1.27.3 failed: nginx:1.27.3 wasn’t found on Docker Hub.',
    );
    expect(text(alert)).toContain('Pulling failed, so the candidate wasn’t scanned.');
    expect(alert.querySelector('a')).toBeNull();
    expect([...el.querySelectorAll('ol.steps li')].map((s) => s.className)).toEqual([
      'done',
      'fail',
      'pending',
    ]);
    const got: string[] = [];
    f.componentInstance.retry.subscribe((t) => got.push(t));
    alert.querySelector<HTMLButtonElement>('button')!.click();
    expect(got).toEqual(['1.27.3']);
  });

  it('links a failed scan', () => {
    const el = render(
      evaluation({
        status: 'failed',
        step: 'candidate_scan',
        failedScanId: CANDIDATE_SCAN,
        error: { code: 'scan_failed', message: 'trivy exited 1' },
      }),
    ).nativeElement as HTMLElement;
    expect(el.querySelector('[role=alert] a')?.getAttribute('href')).toBe(
      `/scans/${CANDIDATE_SCAN}`,
    );
  });

  it('says so when a poll failed', () => {
    const el = render(evaluation(), true).nativeElement as HTMLElement;
    expect(text(el.querySelector('.stale'))).toBe('Couldn’t refresh — retrying');
  });

  describe('Export', () => {
    const menu = (f: ReturnType<typeof render>) =>
      f.debugElement.query(By.directive(ExportMenu))?.componentInstance as ExportMenu | undefined;

    it('loads every row once per evaluation', async () => {
      const f = render(succeeded());
      expect(menu(f)!.note()).toBe('All 161 CVEs: 110 fixed, 2 added, 49 in both');
      expect(getAll).not.toHaveBeenCalled();
      const load = () => firstValueFrom(menu(f)!.load()());
      expect((await load())?.fileName).toBe('dctri-upgrade-nginx-1.25.3-to-1.27.3');
      await load();
      expect(getAll).toHaveBeenCalledExactlyOnceWith(succeeded().id);
      f.componentRef.setInput('evaluation', succeeded({ id: 'other' }));
      f.detectChanges();
      await load();
      expect(getAll).toHaveBeenLastCalledWith('other');
    });

    it('answers null when loading fails, and tries again the next time', async () => {
      const f = render(succeeded());
      getAll.mockReturnValueOnce(of({ kind: 'failed', reason: 'server' }));
      expect(await firstValueFrom(menu(f)!.load()())).toBeNull();
      expect(await firstValueFrom(menu(f)!.load()())).not.toBeNull();
    });

    it('is there only with results', () => {
      expect(
        menu(render(succeeded({ wouldFix: null, wouldIntroduce: null, stillPresent: null }))),
      ).toBeUndefined();
      TestBed.resetTestingModule();
      expect(menu(render(evaluation({ status: 'running', step: 'pull' })))).toBeUndefined();
    });
  });

  describe('Search', () => {
    const cve = (n: number) =>
      row({ vulnerabilityId: `CVE-1-${n}`, pkgName: `lib${n}`, title: '' });
    const every = Array.from({ length: 110 }, (_, n) => cve(n));
    const all = succeeded({ wouldFix: group(110, {}, every) });

    function search(f: ReturnType<typeof render>, q: string) {
      typeSearch(f.nativeElement as HTMLElement, q);
      f.detectChanges(); // the effect that loads the rows
      f.detectChanges();
    }
    const cves = (el: HTMLElement) => el.querySelectorAll('.rows tbody tr').length;

    it('loads every row on the first search, once, and lists at most 50 matches', () => {
      const f = render(succeeded());
      const el = f.nativeElement as HTMLElement;
      const rowsAnswer = new Subject<GetEvaluationResult>();
      getAll.mockReturnValue(rowsAnswer);
      expect(getAll).not.toHaveBeenCalled();
      search(f, 'lib');
      expect(text(el.querySelector('.count'))).toBe('Loading every CVE…');
      expect(el.querySelector('.no-match')).toBeNull();
      rowsAnswer.next({ kind: 'ok', evaluation: all });
      f.detectChanges();
      expect(text(el.querySelector('.count'))).toBe('110 of 110 CVEs');
      expect(cves(el)).toBe(50);
      expect(text(el.querySelector('.foot .muted'))).toBe(
        'Showing the 50 most severe of 110 matches',
      );
      expect(text(el.querySelector('.foot a'))).toBe('View all 110');
      search(f, 'lib109'); // not among the rows the panel was sent
      expect(cves(el)).toBe(1);
      search(f, 'zed');
      expect(text(el.querySelector('.no-match .title'))).toBe('No CVEs match “zed”.');
      expect(getAll).toHaveBeenCalledTimes(1);
    });

    it('says when the rows can’t be loaded, and tries again', () => {
      const f = render(succeeded());
      const el = f.nativeElement as HTMLElement;
      getAll.mockReturnValueOnce(of({ kind: 'failed', reason: 'server' }));
      getAll.mockReturnValue(of({ kind: 'ok', evaluation: all }));
      search(f, 'lib1');
      expect(text(el.querySelector('.search-failed'))).toContain('Couldn’t load every CVE');
      expect(el.querySelector('.no-match')).toBeNull();
      el.querySelector<HTMLButtonElement>('.search-failed button')!.click();
      f.detectChanges();
      expect(el.querySelector('.search-failed')).toBeNull();
      expect(cves(el)).toBeGreaterThan(0);
    });

    it('drops the search when another evaluation opens', () => {
      const f = render(succeeded());
      search(f, 'lib');
      f.componentRef.setInput('evaluation', succeeded({ id: 'other' }));
      f.detectChanges();
      const el = f.nativeElement as HTMLElement;
      expect(el.querySelector<HTMLInputElement>('input[type=search]')!.value).toBe('');
      expect(cves(el)).toBe(2);
    });
  });
});
