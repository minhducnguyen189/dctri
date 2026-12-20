import { TestBed } from '@angular/core/testing';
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
import { NGINX_TAGS } from '../core/registry/registry.fixtures';
import { RegistryError, TagListResult } from '../core/registry/registry.model';
import { RegistryService } from '../core/registry/registry.service';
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

  beforeEach(() => {
    stored = [];
    gets = {};
    starts = [];
    lists = 0;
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
      expect(text('app-evaluation-panel h2')).toBe('1.25.3 to 1.27.3');
      expect(text('app-evaluated-tags .sub')).toBe('against current 1.25.3');
      const row = [...el.querySelectorAll('app-tag-group tbody tr')].find((r) =>
        r.textContent?.includes('1.27.3'),
      )!;
      expect(text('app-tag-group .done')).toBe('fixes 110 · adds 2');
      expect(row.querySelector('button')?.textContent?.trim()).toBe('View');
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
});
