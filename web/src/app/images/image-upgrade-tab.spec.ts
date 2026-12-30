import { TestBed } from '@angular/core/testing';
import { MatDialog } from '@angular/material/dialog';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { Observable, Subject, of } from 'rxjs';

import { EvaluationService } from '../core/evaluations/evaluation.service';
import { evaluation, succeeded } from '../core/evaluations/evaluations.fixtures';
import {
  Evaluation,
  GetEvaluationResult,
  StartEvaluationResult,
} from '../core/evaluations/evaluations.model';
import { ImageDetail } from '../core/images/images.model';
import { PullService } from '../core/pulls/pull.service';
import { pullJob, pulled } from '../core/pulls/pulls.fixtures';
import { ListPullsResult, PullJob } from '../core/pulls/pulls.model';
import { NGINX_TAGS } from '../core/registry/registry.fixtures';
import { RegistryError, TagList, TagListResult } from '../core/registry/registry.model';
import { RegistryService } from '../core/registry/registry.service';
import { typeSearch } from '../shared/table-search/testing';
import { ImageContext } from './image-context';
import { ImageUpgradeTab } from './image-upgrade-tab';

const nginx: ImageDetail = {
  id: 'sha256:' + 'a'.repeat(64),
  tags: [
    { repository: 'nginx', tag: '1.25.3' },
    { repository: 'nginx', tag: '1.25' },
  ],
  size: 1,
  created: null,
  containers: [],
};

const rateLimited: RegistryError = {
  code: 'rate_limited',
  registry: 'Docker Hub',
  repository: 'nginx',
  host: '',
  retryAfter: 240,
};

describe('ImageUpgradeTab', () => {
  let harness: RouterTestingHarness;
  let el: HTMLElement;
  let context: ImageContext;
  let calls: { ref: string; refresh: boolean; answer: Subject<TagListResult> }[];
  let stored: Evaluation[];
  let gets: Record<string, GetEvaluationResult>;
  let starts: {
    imageId: string;
    ref: string;
    tag: string;
    answer: Subject<StartEvaluationResult>;
  }[];
  let lists: number;
  let pullLists: { repository: string; answer: Subject<ListPullsResult> }[];
  let dialogOpen: ReturnType<typeof vi.fn>;
  let dialogClosed: Subject<PullJob | undefined>;

  beforeEach(() => {
    stored = [];
    gets = {};
    starts = [];
    lists = 0;
    pullLists = [];
    dialogClosed = new Subject();
    dialogOpen = vi.fn(() => ({ afterClosed: () => dialogClosed }));
  });

  async function open(image: ImageDetail, url = '/upgrade') {
    calls = [];
    context = new ImageContext();
    context.image.set(image);
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: 'upgrade', component: ImageUpgradeTab }]),
        { provide: ImageContext, useValue: context },
        {
          provide: EvaluationService,
          useValue: {
            listForImage: () => {
              lists++;
              return of({ kind: 'ok', evaluations: stored });
            },
            get: (id: string): Observable<GetEvaluationResult> =>
              of(gets[id] ?? { kind: 'not-found' }),
            start: (imageId: string, ref: string, tag: string) => {
              const answer = new Subject<StartEvaluationResult>();
              starts.push({ imageId, ref, tag, answer });
              return answer;
            },
          },
        },
        {
          provide: PullService,
          useValue: {
            list: (repository: string) => {
              const answer = new Subject<ListPullsResult>();
              pullLists.push({ repository, answer });
              return answer;
            },
          },
        },
        { provide: MatDialog, useValue: { open: dialogOpen } },
        {
          provide: RegistryService,
          useValue: {
            tags: (ref: string, refresh = false) => {
              const answer = new Subject<TagListResult>();
              calls.push({ ref, refresh, answer });
              return answer;
            },
          },
        },
      ],
    });
    harness = await RouterTestingHarness.create();
    await harness.navigateByUrl(url);
    el = harness.routeNativeElement!;
  }

  async function answer(r: TagListResult) {
    const c = calls.at(-1)!;
    c.answer.next(r);
    c.answer.complete();
    await harness.fixture.whenStable();
  }

  const text = (sel: string) => el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim();
  const headings = () => [...el.querySelectorAll('app-tag-group h2')].map((h) => h.textContent);
  const button = (label: string) =>
    [...el.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent?.trim() === label,
    );

  it('shows the empty state for an untagged image, without a request', async () => {
    await open({ ...nginx, tags: [] });
    expect(calls).toEqual([]);
    expect(text('.empty h2')).toBe('No tag to compare');
    expect(text('.empty p')).toBe('This image has no tag, so there’s nothing to compare against.');
  });

  it('loads the first tag, then shows the groups (AC 1, 3, 5)', async () => {
    await open(nginx);
    expect(calls.map((c) => [c.ref, c.refresh])).toEqual([['nginx:1.25.3', false]]);
    expect(text('[role=status]')).toBe('Loading tags…');
    await answer({ kind: 'ok', list: NGINX_TAGS });
    expect(text('.meta .muted')).toMatch(/^Current: 1\.25\.3 · Docker Hub · fetched /);
    expect(headings()).toEqual(['Same minor', 'Same major', 'Newer major', 'Other tags']);
    expect([...el.querySelectorAll('app-tag-group .sub')].map((s) => s.textContent)).toEqual([
      '1.25.x',
      '1.x',
      '2.x and up',
      'not version numbers',
    ]);
    expect(text('app-tag-group:nth-of-type(3) .none')).toBe('No newer major version.');
    expect(text('app-manual-tag-form h2')).toBe('Tag not listed?');
  });

  it('offers a Tag picker for an image with several tags, kept in ?tag', async () => {
    await open(nginx, '/upgrade?tag=nginx:1.25');
    expect(calls.at(-1)!.ref).toBe('nginx:1.25');
    const select = el.querySelector<HTMLSelectElement>('select')!;
    expect([...select.options].map((o) => o.value)).toEqual(['nginx:1.25.3', 'nginx:1.25']);
    expect(select.value).toBe('nginx:1.25');
    select.value = 'nginx:1.25.3';
    select.dispatchEvent(new Event('change'));
    await harness.fixture.whenStable();
    expect(TestBed.inject(Router).url).toBe('/upgrade?tag=nginx:1.25.3');
    expect(calls.at(-1)!.ref).toBe('nginx:1.25.3');
  });

  it('falls back to the first tag for an unknown ?tag, and hides the picker for one tag', async () => {
    await open({ ...nginx, tags: [nginx.tags[0]] }, '/upgrade?tag=evil:1');
    expect(calls.at(-1)!.ref).toBe('nginx:1.25.3');
    expect(el.querySelector('select')).toBeNull();
  });

  it('refreshes with refresh=1, keeping the list while it runs, then announces it', async () => {
    await open(nginx);
    await answer({ kind: 'ok', list: NGINX_TAGS });
    button('Refresh')!.click();
    await harness.fixture.whenStable();
    expect(calls.at(-1)!.refresh).toBe(true);
    expect(button('Refreshing…')?.getAttribute('aria-disabled')).toBe('true');
    expect(headings()).toContain('Same minor');
    button('Refreshing…')!.click(); // ignored while busy
    expect(calls).toHaveLength(2);
    await answer({ kind: 'ok', list: { ...NGINX_TAGS, cached: false } });
    expect(text('[aria-live=polite]')).toBe('Tags refreshed');
  });

  it('keeps the list and shows the error when a refresh fails', async () => {
    await open(nginx);
    await answer({ kind: 'ok', list: NGINX_TAGS });
    button('Refresh')!.click();
    await answer({ kind: 'registry-error', error: rateLimited });
    expect(text('app-banner.problem strong')).toBe(
      'Could not fetch tags: Docker Hub rate limit reached (429 Too Many Requests). Try again in 4 min.',
    );
    expect(headings()).toContain('Same minor');
  });

  it('shows "Could not fetch tags" and a prominent field when the registry fails (AC 4)', async () => {
    await open(nginx);
    await answer({
      kind: 'registry-error',
      error: { ...rateLimited, code: 'not_found', repository: 'acme/api' },
    });
    expect(text('app-banner.problem strong')).toBe(
      'Could not fetch tags: acme/api wasn’t found on Docker Hub. It may be private or built locally.',
    );
    expect(el.querySelector('app-banner.problem code')?.textContent).toBe('acme/api');
    expect(el.querySelector('app-banner.problem')?.getAttribute('role')).toBe('alert');
    expect(text('app-manual-tag-form h2')).toBe('Type a tag instead');
    button('Try again')!.click();
    expect(calls.at(-1)!.refresh).toBe(false);
    expect(calls).toHaveLength(2);
  });

  it('has no Try again for an unsupported registry', async () => {
    await open(nginx);
    await answer({
      kind: 'registry-error',
      error: {
        code: 'unsupported_registry',
        registry: '',
        repository: '',
        host: 'registry.example.com',
        retryAfter: 0,
      },
    });
    expect(text('app-banner.problem strong')).toBe(
      'Could not fetch tags: registry.example.com isn’t supported. dctri reads tags from Docker Hub, ghcr.io and quay.io.',
    );
    expect(button('Try again')).toBeUndefined();
    expect(el.querySelector('app-manual-tag-form')).toBeTruthy();
  });

  it('shows dctri’s own failure with Try again and no manual field', async () => {
    await open(nginx);
    await answer({ kind: 'failed', reason: 'unreachable' });
    expect(text('app-banner.problem')).toContain('Couldn’t load tags.');
    expect(text('app-banner.problem')).toContain('docker compose ps');
    expect(el.querySelector('app-manual-tag-form')).toBeNull();
    button('Try again')!.click();
    expect(calls).toHaveLength(2);
  });

  it('says when the current tag is the newest version', async () => {
    await open(nginx);
    await answer({
      kind: 'ok',
      list: { ...NGINX_TAGS, current: '1.27.3', sameMinor: [], sameMajor: [], newerMajor: [] },
    });
    expect(text('app-banner.note')).toBe(
      '1.27.3 is the newest version on Docker Hub. Only tags shaped like 1.27.3 are compared.',
    );
    expect(headings()).toEqual(['Other tags']);
  });

  it('lists the highest version tags when the current tag isn’t a version', async () => {
    await open(nginx);
    await answer({
      kind: 'ok',
      list: {
        ...NGINX_TAGS,
        current: 'stable',
        versioned: false,
        sameMinor: [],
        sameMajor: [],
        versions: ['2024.12.1', '2024.12.0'],
      },
    });
    expect(text('app-banner.note')).toBe(
      'stable isn’t a version number, so dctri can’t tell which tags are newer. The 2 highest version tags are listed instead.',
    );
    expect(headings()).toEqual(['Version tags', 'Other tags']);
  });

  it('drops the count and the Version tags group when there are no version tags', async () => {
    await open(nginx);
    await answer({
      kind: 'ok',
      list: {
        ...NGINX_TAGS,
        current: 'server',
        versioned: false,
        sameMinor: [],
        sameMajor: [],
        versions: [],
      },
    });
    expect(text('app-banner.note')).toBe(
      'server isn’t a version number, so dctri can’t tell which tags are newer.',
    );
    expect(headings()).toEqual(['Other tags']);
  });

  it('draws only Same major and Newer major for two-part versions, and notes a truncated list', async () => {
    await open(nginx);
    await answer({
      kind: 'ok',
      list: {
        ...NGINX_TAGS,
        current: '15.4-alpine',
        sameMinor: [],
        sameMajor: ['15.5-alpine'],
        truncated: true,
      },
    });
    expect(headings()).toEqual(['Same major', 'Newer major', 'Other tags']);
    expect(text('app-tag-group .sub')).toBe('15.x');
    expect(el.textContent).toContain('Showing tags from the first 20,000 the registry listed.');
  });

  describe('evaluations (story 017)', () => {
    const url = () => harness.routeNativeElement && TestBed.inject(Router).url;

    it('starts an evaluation from a tag row, opens it in ?eval and reloads the list', async () => {
      await open(nginx);
      await answer({ kind: 'ok', list: NGINX_TAGS });
      expect(lists).toBe(1);
      const evalButton = el.querySelector<HTMLButtonElement>(
        'app-tag-group button[aria-label="Evaluate 1.27.3"]',
      )!;
      evalButton.click();
      expect(starts.map((c) => [c.imageId, c.ref, c.tag])).toEqual([
        [nginx.id, 'nginx:1.25.3', '1.27.3'],
      ]);
      const running = evaluation({ status: 'running', step: 'current_scan' });
      gets[running.id] = { kind: 'ok', evaluation: running };
      starts[0].answer.next({ kind: 'ok', evaluation: running, created: true });
      await harness.fixture.whenStable();
      expect(url()).toContain(`eval=${running.id}`);
      expect(text('app-evaluation-panel .line')).toBe(
        'Step 1 of 3 · Scanning the current image, nginx:1.25.3',
      );
      expect(lists).toBe(2);
      expect(el.contains(document.activeElement)).toBe(true);
      expect(document.activeElement?.id).toBe('ev-heading');
    });

    it('evaluates a typed tag', async () => {
      await open(nginx);
      await answer({ kind: 'ok', list: NGINX_TAGS });
      const input = el.querySelector<HTMLInputElement>('app-manual-tag-form input')!;
      input.value = '1.28.0';
      input.dispatchEvent(new Event('input'));
      el.querySelector('app-manual-tag-form form')!.dispatchEvent(new Event('submit'));
      expect(starts.at(-1)?.tag).toBe('1.28.0');
    });

    it('opens ?eval on load, lists evaluated tags and marks rows with View (AC 5)', async () => {
      const done = succeeded();
      stored = [done];
      gets[done.id] = { kind: 'ok', evaluation: done };
      await open(nginx, `/upgrade?eval=${done.id}`);
      await answer({ kind: 'ok', list: NGINX_TAGS });
      expect(text('app-evaluation-panel h2')).toBe('1.27.3 has 108 fewer CVEs than 1.25.3');
      expect(text('app-evaluated-tags .sub')).toBe('against current 1.25.3');
      const row = [...el.querySelectorAll('app-tag-group tbody tr')].find((r) =>
        r.textContent?.includes('1.27.3'),
      )!;
      expect(text('app-tag-group .done')).toBe('fixes 110 · adds 2');
      expect(row.querySelector('button:not(.pull)')?.textContent?.trim()).toBe('View');
      expect(starts).toEqual([]);
    });

    it('closes the panel and drops ?eval', async () => {
      const done = succeeded();
      gets[done.id] = { kind: 'ok', evaluation: done };
      await open(nginx, `/upgrade?eval=${done.id}`);
      await answer({ kind: 'ok', list: NGINX_TAGS });
      button('Close')!.click();
      await harness.fixture.whenStable();
      expect(url()).not.toContain('eval=');
      expect(el.querySelector('app-evaluation-panel')).toBeNull();
    });

    it('ignores an evaluation of another image', async () => {
      const other = succeeded({ imageId: 'sha256:' + 'b'.repeat(64) });
      gets[other.id] = { kind: 'ok', evaluation: other };
      await open(nginx, `/upgrade?eval=${other.id}`);
      await answer({ kind: 'ok', list: NGINX_TAGS });
      expect(el.querySelector('app-evaluation-panel')).toBeNull();
    });

    it('shows why Evaluate did not start', async () => {
      await open(nginx);
      await answer({ kind: 'ok', list: NGINX_TAGS });
      el.querySelector<HTMLButtonElement>(
        'app-tag-group button[aria-label="Evaluate 1.27.3"]',
      )!.click();
      starts[0].answer.next({ kind: 'image-gone' });
      await harness.fixture.whenStable();
      expect(text('[role=alert]')).toBe(
        'Couldn’t start the evaluation. This image is no longer on the host.',
      );
    });
  });

  describe('Suggest (story 018)', () => {
    const url = () => TestBed.inject(Router).url;
    const suggestBtn = () => el.querySelector<HTMLButtonElement>('button.suggest')!;
    const ago = (ms: number) => new Date(Date.now() - ms).toISOString();
    const HOUR = 3_600_000;

    it('evaluates only candidates without a fresh result and opens the card (AC 1)', async () => {
      const fresh = succeeded({ id: 'e-minor', candidateTag: '1.25.5', finishedAt: ago(3 * HOUR) });
      stored = [fresh];
      await open(nginx);
      await answer({ kind: 'ok', list: NGINX_TAGS });
      expect(suggestBtn().getAttribute('aria-disabled')).not.toBe('true');
      suggestBtn().click();
      await harness.fixture.whenStable();
      expect(url()).toContain('suggest=1');
      expect(starts.map((c) => [c.ref, c.tag])).toEqual([['nginx:1.25.3', '1.27.3']]);
      const running = evaluation({ id: 'e-major', status: 'running', step: 'pull' });
      stored = [running, fresh];
      starts[0].answer.next({ kind: 'ok', evaluation: running, created: true });
      await harness.fixture.whenStable();
      expect(text('app-suggestion-card .progress')).toContain('Evaluating 2 candidates…');
      expect(text('button.suggest')).toBe('Suggesting…');
      expect(document.activeElement?.id).toBe('suggest-heading');
    });

    it('starts candidates in order, same minor first, and re-evaluates stale results', async () => {
      stored = [succeeded({ id: 'e-minor', candidateTag: '1.25.5', finishedAt: ago(25 * HOUR) })];
      await open(nginx);
      await answer({ kind: 'ok', list: NGINX_TAGS });
      suggestBtn().click();
      expect(starts.map((c) => c.tag)).toEqual(['1.25.5']);
      starts[0].answer.next({
        kind: 'ok',
        evaluation: evaluation({ candidateTag: '1.25.5' }),
        created: true,
      });
      expect(starts.map((c) => c.tag)).toEqual(['1.25.5', '1.27.3']);
    });

    it('shows the recommendation from stored results on load, without starting anything (AC 2)', async () => {
      stored = [
        succeeded({ id: 'e-major', finishedAt: ago(HOUR) }),
        succeeded({ id: 'e-minor', candidateTag: '1.25.5', finishedAt: ago(HOUR) }),
      ];
      await open(nginx, '/upgrade?suggest=1');
      await answer({ kind: 'ok', list: NGINX_TAGS });
      expect(starts).toEqual([]);
      expect(text('app-suggestion-card .rec-title')).toBe('Recommended: 1.25.5');
      expect(text('app-suggestion-card .reason')).toBe(
        'Fixes 3 CRITICAL and 16 HIGH, introduces 0 CRITICAL/HIGH. 1.27.3 fixes as many; 1.25.5 is the smaller jump.',
      );
    });

    it('polls the evaluation list while a candidate is active', async () => {
      stored = [evaluation({ id: 'e-major', status: 'running', step: 'pull' })];
      await open(nginx, '/upgrade?suggest=1');
      await answer({ kind: 'ok', list: NGINX_TAGS });
      const before = lists;
      await new Promise((r) => setTimeout(r, 2_100)); // SCAN_POLL_MS
      expect(lists).toBeGreaterThan(before);
    });

    it('closes the card and drops ?suggest', async () => {
      await open(nginx, '/upgrade?suggest=1');
      await answer({ kind: 'ok', list: NGINX_TAGS });
      el.querySelector<HTMLButtonElement>('[aria-label="Close suggestion"]')!.click();
      await harness.fixture.whenStable();
      expect(url()).not.toContain('suggest=');
      expect(el.querySelector('app-suggestion-card')).toBeNull();
    });

    it('shows why a candidate did not start', async () => {
      await open(nginx);
      await answer({ kind: 'ok', list: NGINX_TAGS });
      suggestBtn().click();
      starts[0].answer.next({ kind: 'failed', reason: 'server' });
      await harness.fixture.whenStable();
      expect(text('[role=alert]')).toContain('Couldn’t start the evaluation.');
      expect(starts.length).toBe(1);
    });

    const cases: [string, TagList, string][] = [
      [
        'not a version',
        {
          ...NGINX_TAGS,
          current: 'latest',
          versioned: false,
          sameMinor: [],
          sameMajor: [],
          versions: ['1.27.3'],
        },
        'latest isn’t a version number. Pick a tag below to evaluate.',
      ],
      [
        'only a newer major',
        { ...NGINX_TAGS, sameMinor: [], sameMajor: [], newerMajor: ['2.0.0'] },
        'Only newer major versions exist, and they aren’t suggested. Evaluate one manually.',
      ],
      [
        'up to date',
        { ...NGINX_TAGS, sameMinor: [], sameMajor: [], newerMajor: [] },
        '1.25.3 is already the newest version. Pick another tag below to evaluate.',
      ],
    ];
    for (const [name, list, why] of cases) {
      it(`disables Suggest with the reason when ${name} (AC 4)`, async () => {
        await open(nginx);
        await answer({ kind: 'ok', list });
        const b = suggestBtn();
        expect(b.getAttribute('aria-disabled')).toBe('true');
        expect(b.getAttribute('aria-describedby')).toBe('suggest-why');
        expect(b.title).toBe(why);
        expect(text('#suggest-why')).toBe(why);
        b.click();
        expect(starts).toEqual([]);
      });
    }
  });

  describe('pulls (story 020)', () => {
    async function pulls(list: PullJob[]) {
      pullLists.at(-1)!.answer.next({ kind: 'ok', pulls: list });
      await harness.fixture.whenStable();
    }
    const dialogData = () => dialogOpen.mock.calls.at(-1)?.[1]?.data;

    it('loads the repository’s pulls and shows their chips on the rows', async () => {
      await open(nginx);
      await answer({ kind: 'ok', list: NGINX_TAGS });
      expect(pullLists.map((p) => p.repository)).toEqual(['nginx']);
      await pulls([pulled({ tag: '1.25.5', ref: 'nginx:1.25.5' })]);
      expect(text('app-tag-group td.pst')).toBe('Pulled');
    });

    it('opens the Pull dialog from a row and reloads the pulls when it closes (AC 1)', async () => {
      await open(nginx);
      await answer({ kind: 'ok', list: NGINX_TAGS });
      await pulls([]);
      el.querySelector<HTMLButtonElement>(
        'app-tag-group button[aria-label="Pull 1.27.3"]',
      )!.click();
      await vi.waitFor(() => expect(dialogOpen).toHaveBeenCalled());
      expect(dialogData()).toEqual({ ref: 'nginx:1.27.3', registry: 'Docker Hub', job: undefined });
      dialogClosed.next(pullJob());
      expect(pullLists).toHaveLength(2);
    });

    it('pulls a typed tag', async () => {
      await open(nginx);
      await answer({ kind: 'ok', list: NGINX_TAGS });
      const input = el.querySelector<HTMLInputElement>('app-manual-tag-form input')!;
      input.value = '1.28.0';
      input.dispatchEvent(new Event('input'));
      el.querySelector<HTMLButtonElement>('app-manual-tag-form button.pull')!.click();
      await vi.waitFor(() => expect(dialogOpen).toHaveBeenCalled());
      expect(dialogData()?.ref).toBe('nginx:1.28.0');
    });

    it('reopens a running pull from its chip, skipping confirm', async () => {
      await open(nginx);
      await answer({ kind: 'ok', list: NGINX_TAGS });
      const running = pullJob({ tag: '1.27.3' });
      await pulls([running]);
      el.querySelector<HTMLButtonElement>('app-tag-group td.pst button')!.click();
      await vi.waitFor(() => expect(dialogOpen).toHaveBeenCalled());
      expect(dialogData()).toEqual({ ref: running.ref, registry: 'Docker Hub', job: running });
    });

    it('announces a pull that ended while the dialog was closed', async () => {
      await open(nginx);
      await answer({ kind: 'ok', list: NGINX_TAGS });
      await pulls([pullJob()]);
      el.querySelector<HTMLButtonElement>('app-tag-group td.pst button')!.click();
      await vi.waitFor(() => expect(dialogOpen).toHaveBeenCalled());
      dialogClosed.next(pullJob());
      await pulls([pulled()]);
      expect(text('.sr-only[aria-live="polite"]')).toBe('Pulled nginx:1.27.3');
      expect(text('app-tag-group td.pst app-status-chip')).toBe('Pulled');
    });
  });

  it('searches every tag group at once, hiding those without a match', async () => {
    await open(nginx);
    await answer({ kind: 'ok', list: NGINX_TAGS });
    const search = async (q: string) => {
      typeSearch(el, q);
      await harness.fixture.whenStable();
    };
    await search('1.2');
    expect(headings()).toEqual(['Same minor', 'Same major']);
    expect(text('app-table-search .count')).toBe('4 of 6 tags');
    await search('MAIN');
    expect(headings()).toEqual(['Other tags']);
    await search('zed');
    expect(headings()).toEqual([]);
    expect(text('.no-match .title')).toBe('No tags match “zed”.');
    await search('');
    expect(headings()).toEqual(['Same minor', 'Same major', 'Newer major', 'Other tags']);
  });
});
