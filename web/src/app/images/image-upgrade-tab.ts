import { DatePipe, NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  linkedSignal,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { MatButton } from '@angular/material/button';
import { ActivatedRoute, Router } from '@angular/router';
import { Subscription, map } from 'rxjs';

import { EvaluationService } from '../core/evaluations/evaluation.service';
import { PullService } from '../core/pulls/pull.service';
import { PullJob, isPullActive } from '../core/pulls/pulls.model';
import { Evaluation, isEvaluationActive } from '../core/evaluations/evaluations.model';
import { RegistryError, TagList } from '../core/registry/registry.model';
import { RegistryService } from '../core/registry/registry.service';
import { pollWhile } from '../core/scans/poll';
import { relativeTime } from '../scans/scan-time';
import { Banner } from '../shared/banner/banner';
import { FieldControl, FormField } from '../shared/form-field/form-field';
import { matchesQuery } from '../shared/table-search/matches-query';
import { TableSearch } from '../shared/table-search/table-search';
import { evaluatedSummary } from './evaluate-messages';
import { EvaluatedTags } from './evaluated-tags';
import { EvaluationPanel } from './evaluation-panel';
import { ImageContext } from './image-context';
import { ManualTagForm } from './manual-tag-form';
import type { PullDialogData, PullDialogResult } from './pull-dialog';
import { pullAnnouncement } from './pull-messages';
import {
  SuggestionRow,
  pickCandidates,
  rankCandidates,
  reusable,
  suggestDisabledReason,
  suggestDisabledText,
} from './suggest';
import { SuggestionCard } from './suggestion-card';
import { EvaluatedTag, TagGroup } from './tag-group';
import { canRetry, fetchErrorReason, versionLines } from './upgrade-messages';

/** Why tags are missing or stale: the registry's answer, or dctri's own API failing. */
export type UpgradeProblem =
  { kind: 'registry'; error: RegistryError } | { kind: 'server' } | { kind: 'unreachable' };

/** Why Evaluate didn't start; the runtime banner covers a stopped runtime. */
export type StartProblem = 'invalid' | 'image-gone' | 'server' | 'unreachable';

export type UpgradeTabState =
  | { kind: 'untagged' }
  | { kind: 'loading' }
  /** A list; refreshing while Refresh is in flight; problem when a refresh failed (the list stays). */
  | { kind: 'ok'; list: TagList; refreshing: boolean; problem: UpgradeProblem | null }
  | { kind: 'failed'; problem: UpgradeProblem };

/** One group as the template draws it. */
export interface GroupView {
  heading: string;
  subtitle: string;
  tags: string[];
  emptyText: string;
}

const MINUTE = 60_000;

/**
 * Upgrade tab of the image page (/images/:id/upgrade, story 016): newer tags
 * of the selected tag's repository on Docker Hub, ghcr.io or quay.io, grouped
 * by version line, with Refresh, the registry's error, and a field to type a
 * tag. Evaluate pulls and scans a tag and shows what it would fix (story
 * 017); the open evaluation lives in ?eval=. Suggest evaluates the newest
 * same-minor and same-major tags and recommends one (story 018); its card
 * lives in ?suggest=1. Pull pulls one tag in the background (story 020);
 * each tag row shows its newest pull.
 */
@Component({
  selector: 'app-image-upgrade-tab',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    DatePipe,
    NgTemplateOutlet,
    MatButton,
    Banner,
    FormField,
    FieldControl,
    ManualTagForm,
    TagGroup,
    EvaluationPanel,
    EvaluatedTags,
    SuggestionCard,
    TableSearch,
  ],
  templateUrl: './image-upgrade-tab.html',
  styleUrl: './image-upgrade-tab.scss',
})
export class ImageUpgradeTab {
  private readonly registry = inject(RegistryService);
  private readonly evaluations = inject(EvaluationService);
  private readonly pullService = inject(PullService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly image = inject(ImageContext).image;
  private request?: Subscription;

  /** The image's tags as references, in the order the heading uses. */
  readonly refs = computed(() => this.image()?.tags.map((t) => `${t.repository}:${t.tag}`) ?? []);
  private readonly tagParam = toSignal(this.route.queryParamMap.pipe(map((q) => q.get('tag'))), {
    initialValue: null,
  });
  /** ?tag= when it's one of the image's tags, else the first tag; '' when untagged. */
  readonly ref = computed(() => {
    const q = this.tagParam();
    const refs = this.refs();
    return q !== null && refs.includes(q) ? q : (refs[0] ?? '');
  });

  private readonly evalParam = toSignal(this.route.queryParamMap.pipe(map((q) => q.get('eval'))), {
    initialValue: null,
  });
  private readonly panel = viewChild(EvaluationPanel);
  private readonly suggestCard = viewChild(SuggestionCard);
  private readonly suggestParam = toSignal(
    this.route.queryParamMap.pipe(map((q) => q.get('suggest') === '1')),
    { initialValue: false },
  );
  private evalRequest?: Subscription;
  private listRequest?: Subscription;
  private readonly injector = inject(Injector);
  /** The suggestion card takes focus once it's drawn (after Suggest). */
  private focusSuggestion = false;
  /** The evaluation whose panel takes focus once it's drawn (after Evaluate or View). */
  private focusOn: string | null = null;

  /** The open evaluation (?eval=), once loaded; null when none or not this image's. */
  readonly openEval = signal<Evaluation | null>(null);
  /** The last poll of the open evaluation failed. */
  readonly evalStale = signal(false);
  /** Why the last Evaluate didn't start. */
  readonly startProblem = signal<StartProblem | null>(null);
  /** This image's evaluations, newest per candidate tag. */
  readonly evaluated = signal<Evaluation[]>([]);
  /** The evaluations against the selected tag. */
  readonly evaluatedHere = computed(() => {
    const ref = this.ref();
    return this.evaluated().filter((e) => `${e.repository}:${e.currentTag}` === ref);
  });
  /** TagGroup's "fixes 110 · adds 2" per succeeded candidate tag. */
  readonly evaluatedByTag = computed(() => {
    const m = new Map<string, EvaluatedTag>();
    for (const e of this.evaluatedHere()) {
      if (e.status === 'succeeded')
        m.set(e.candidateTag, { id: e.id, summary: evaluatedSummary(e) });
    }
    return m;
  });
  /** The selected tag's repository ("nginx", "ghcr.io/owner/name"); '' when untagged. */
  readonly repository = computed(() => {
    const r = this.ref();
    return r ? r.slice(0, r.lastIndexOf(':')) : '';
  });
  /** The newest pull per tag of that repository (story 020). */
  readonly pulls = signal<PullJob[]>([]);
  readonly pullsByTag = computed(() => {
    const m = new Map<string, PullJob>();
    for (const j of this.pulls()) if (j.repository === this.repository()) m.set(j.tag, j);
    return m;
  });
  readonly pulling = computed(() => this.pulls().some(isPullActive));
  private pullsRequest?: Subscription;

  readonly currentTag = computed(() => {
    const r = this.ref();
    return r.slice(r.lastIndexOf(':') + 1);
  });

  /** Suggest's candidates: the newest same-minor and same-major tags (story 018). */
  readonly candidates = computed(() => {
    const l = this.list();
    return l ? pickCandidates(l) : [];
  });
  /** Why Suggest is disabled; null when it isn't. */
  readonly suggestReason = computed(() => {
    const l = this.list();
    return l ? suggestDisabledReason(l) : null;
  });
  /** The same reason as plain text, for the button's title; '' when enabled. */
  readonly suggestDisabled = computed(() => {
    const r = this.suggestReason();
    return r ? suggestDisabledText(r) : '';
  });
  /** Each candidate with its newest evaluation against the selected tag. */
  readonly suggestionRows = computed((): SuggestionRow[] =>
    this.candidates().map((candidate) => ({
      candidate,
      evaluation: this.evaluatedHere().find((e) => e.candidateTag === candidate.tag) ?? null,
    })),
  );
  readonly suggestion = computed(() => rankCandidates(this.suggestionRows(), this.now()));
  /** The suggestion card is open and has candidates. */
  readonly suggestOpen = computed(() => this.suggestParam() && this.candidates().length > 0);
  /** The open suggestion still has a candidate queued or running. */
  readonly suggesting = computed(
    () => this.suggestOpen() && this.suggestionRows().some((r) => isEvaluationActive(r.evaluation)),
  );

  readonly state = signal<UpgradeTabState>({ kind: 'loading' });
  /** Polite announcement after a refresh. */
  readonly announcement = signal('');
  readonly now = signal(new Date());

  readonly list = computed(() => {
    const s = this.state();
    return s.kind === 'ok' ? s.list : null;
  });
  readonly problem = computed(() => {
    const s = this.state();
    return s.kind === 'failed' || s.kind === 'ok' ? s.problem : null;
  });
  readonly fetchedAgo = computed(() => {
    const l = this.list();
    return l ? relativeTime(l.fetchedAt, this.now()) : '';
  });
  /** A version tag with nothing newer of the same shape. */
  readonly upToDate = computed(() => {
    const l = this.list();
    return !!l && l.versioned && !l.sameMinor.length && !l.sameMajor.length && !l.newerMajor.length;
  });
  /** The version groups to draw, by the current tag's number of parts. */
  readonly groups = computed((): GroupView[] => {
    const l = this.list();
    if (!l) return [];
    if (!l.versioned) {
      // No "Version tags" group when the repository has none.
      return l.versions.length
        ? [
            {
              heading: 'Version tags',
              subtitle: 'highest first',
              tags: l.versions,
              emptyText: 'None',
            },
          ]
        : [];
    }
    const lines = versionLines(l.current);
    if (!lines || this.upToDate()) return [];
    const out: GroupView[] = [];
    if (lines.parts >= 3) {
      out.push({
        heading: 'Same minor',
        subtitle: lines.sameMinor,
        tags: l.sameMinor,
        emptyText: 'None',
      });
    }
    if (lines.parts >= 2) {
      out.push({
        heading: 'Same major',
        subtitle: lines.sameMajor,
        tags: l.sameMajor,
        emptyText: 'None',
      });
    }
    out.push({
      heading: 'Newer major',
      subtitle: lines.newerMajor,
      tags: l.newerMajor,
      emptyText: 'No newer major version.',
    });
    return out;
  });

  /** One search over every tag group; emptied when another of the image's tags is picked. */
  readonly tagQuery = linkedSignal<string, string>({ source: this.ref, computation: () => '' });
  readonly tagSearching = computed(() => this.tagQuery().trim() !== '');
  /** The groups to draw: while searching, only those with a match. */
  readonly shownGroups = computed((): GroupView[] => {
    if (!this.tagSearching()) return this.groups();
    return this.groups()
      .map((g) => ({ ...g, tags: g.tags.filter((t) => matchesQuery(this.tagQuery(), t)) }))
      .filter((g) => g.tags.length > 0);
  });
  readonly otherTags = computed(() =>
    (this.list()?.other ?? []).filter((t) => matchesQuery(this.tagQuery(), t)),
  );
  readonly tagTotal = computed(() => countTags(this.groups()) + (this.list()?.other.length ?? 0));
  readonly tagMatches = computed(() => countTags(this.shownGroups()) + this.otherTags().length);

  protected readonly fetchErrorReason = fetchErrorReason;
  protected readonly canRetry = canRetry;

  constructor() {
    effect(() => {
      const ref = this.ref();
      untracked(() => this.load(ref, false));
    });
    effect(() => {
      const id = this.image()?.id;
      untracked(() => (id ? this.loadEvaluations(id) : this.evaluated.set([])));
    });
    effect(() => {
      const id = this.evalParam();
      untracked(() => this.loadEvaluation(id));
    });
    pollWhile(
      computed(() => isEvaluationActive(this.openEval())),
      () => {
        // Here and below: let an answer slower than the interval arrive.
        if (this.evalRequest?.closed !== false) {
          this.loadEvaluation(this.openEval()?.id ?? null, true);
        }
      },
    );
    effect(() => {
      const card = this.suggestCard();
      if (card && this.focusSuggestion) {
        this.focusSuggestion = false;
        card.focus();
      }
    });
    effect(() => {
      const repo = this.repository();
      untracked(() => (repo ? this.loadPulls(repo) : this.pulls.set([])));
    });
    pollWhile(this.pulling, () => {
      if (this.pullsRequest?.closed !== false) this.loadPulls(this.repository());
    });
    pollWhile(this.suggesting, () => {
      const id = this.image()?.id;
      if (id && this.listRequest?.closed !== false) this.loadEvaluations(id);
    });
    const tick = setInterval(() => this.now.set(new Date()), MINUTE);
    inject(DestroyRef).onDestroy(() => {
      clearInterval(tick);
      this.request?.unsubscribe();
      this.evalRequest?.unsubscribe();
      this.listRequest?.unsubscribe();
      this.pullsRequest?.unsubscribe();
    });
  }

  /** Pull (story 020): open the dialog for a tag of the selected repository. */
  openPull(tag: string): void {
    const repo = this.repository();
    if (!repo) return;
    const running = this.pullsByTag().get(tag);
    void this.openPullDialog({
      ref: `${repo}:${tag}`,
      registry: this.list()?.registry ?? running?.registry ?? '',
      job: isPullActive(running) ? running : undefined,
    });
  }

  /** A tag row's pull chip: reopen that pull. */
  showPull(job: PullJob): void {
    void this.openPullDialog({ ref: job.ref, registry: job.registry, job });
  }

  /** MatDialog and the dialog load on first use, as Scan all does. */
  private async openPullDialog(data: PullDialogData): Promise<void> {
    const [{ MatDialog }, { PullDialog }] = await Promise.all([
      import('@angular/material/dialog'),
      import('./pull-dialog'),
    ]);
    this.injector
      .get(MatDialog)
      .open<InstanceType<typeof PullDialog>, PullDialogData, PullDialogResult>(PullDialog, {
        data,
        autoFocus: 'first-tabbable',
        restoreFocus: true,
        ariaLabelledBy: 'pull-title',
        width: '480px',
        maxWidth: 'calc(100vw - 32px)',
      })
      .afterClosed()
      .subscribe(() => {
        const repo = this.repository();
        if (repo) this.loadPulls(repo);
      });
  }

  /** Loads the repository's pulls; announces a pull that ended since the last load. */
  private loadPulls(repository: string): void {
    if (!repository) return;
    this.pullsRequest?.unsubscribe();
    const before = new Map(this.pulls().map((j) => [j.id, j]));
    this.pullsRequest = this.pullService.list(repository).subscribe((r) => {
      if (r.kind !== 'ok' || repository !== this.repository()) return;
      const ended = r.pulls.find((j) => isPullActive(before.get(j.id)) && !isPullActive(j));
      if (ended) this.announcement.set(pullAnnouncement(ended));
      this.pulls.set(r.pulls);
    });
  }

  /** Evaluate (or Re-evaluate / Try again) a candidate tag against the selected tag. */
  evaluate(tag: string): void {
    const image = this.image();
    const ref = this.ref();
    if (!image || !ref) return;
    this.startProblem.set(null);
    this.evaluations.start(image.id, ref, tag).subscribe((r) => {
      switch (r.kind) {
        case 'ok':
          this.openEval.set(r.evaluation);
          this.evalStale.set(false);
          this.focusOn = null;
          this.focusPanelSoon();
          this.setEvalParam(r.evaluation.id);
          this.loadEvaluations(image.id);
          return;
        case 'runtime-down':
          return; // the runtime banner says so
        case 'failed':
          this.startProblem.set(r.reason);
          return;
        default:
          this.startProblem.set(r.kind);
      }
    });
  }

  /**
   * Suggest (story 018 AC 1): evaluate each candidate that has no active or
   * fresh (under 24 h) evaluation, same-minor first, and open the card.
   */
  suggest(): void {
    const image = this.image();
    const ref = this.ref();
    if (!image || !ref || this.suggestDisabled() || this.suggesting()) return;
    this.startProblem.set(null);
    this.setQueryParams({ suggest: '1' });
    const card = this.suggestCard();
    if (card) card.focus();
    else this.focusSuggestion = true;
    const now = new Date();
    const todo = this.suggestionRows()
      .filter((r) => !reusable(r.evaluation, now))
      .map((r) => r.candidate.tag);
    this.startNext(image.id, ref, todo);
  }

  /** Starts the tags one after another, so the server queues them in this order. */
  private startNext(imageId: string, ref: string, tags: string[]): void {
    const [tag, ...rest] = tags;
    if (tag === undefined) {
      this.loadEvaluations(imageId);
      return;
    }
    this.evaluations.start(imageId, ref, tag).subscribe((r) => {
      switch (r.kind) {
        case 'ok':
          this.startNext(imageId, ref, rest);
          return;
        case 'runtime-down':
          break; // the runtime banner says so
        case 'failed':
          this.startProblem.set(r.reason);
          break;
        default:
          this.startProblem.set(r.kind);
      }
      this.loadEvaluations(imageId);
    });
  }

  /** Close the suggestion card: remove ?suggest=. */
  closeSuggestion(): void {
    this.setQueryParams({ suggest: null });
  }

  /** View a stored evaluation. */
  view(id: string): void {
    if (this.openEval()?.id === id) {
      this.panel()?.focus();
      return;
    }
    this.focusOn = id;
    this.setEvalParam(id);
  }

  /** Moves focus to the panel's heading after the next render. */
  private focusPanelSoon(): void {
    afterNextRender(() => this.panel()?.focus(), { injector: this.injector });
  }

  /** Close or Dismiss: remove ?eval=. */
  closeEval(): void {
    this.setEvalParam(null);
  }

  private setEvalParam(id: string | null): void {
    this.setQueryParams({ eval: id });
  }

  private setQueryParams(queryParams: Record<string, string | null>): void {
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams,
      queryParamsHandling: 'merge',
      replaceUrl: true,
    });
  }

  /** Loads ?eval='s evaluation; poll keeps the panel while a request fails. */
  private loadEvaluation(id: string | null, poll = false): void {
    this.evalRequest?.unsubscribe();
    if (!id) {
      this.openEval.set(null);
      return;
    }
    if (!poll && this.openEval()?.id !== id) this.openEval.set(null);
    const before = this.openEval();
    this.evalRequest = this.evaluations.get(id).subscribe((r) => {
      this.now.set(new Date());
      switch (r.kind) {
        case 'ok': {
          // An id from another image is ignored.
          if (r.evaluation.imageId !== this.image()?.id) {
            this.openEval.set(null);
            return;
          }
          this.openEval.set(r.evaluation);
          this.evalStale.set(false);
          if (this.focusOn === id) {
            this.focusOn = null;
            this.focusPanelSoon();
          }
          if (isEvaluationActive(before) && !isEvaluationActive(r.evaluation)) {
            this.loadEvaluations(r.evaluation.imageId);
          }
          return;
        }
        case 'not-found':
          this.openEval.set(null);
          return;
        default:
          this.evalStale.set(this.openEval() !== null);
      }
    });
  }

  private loadEvaluations(imageId: string): void {
    this.listRequest?.unsubscribe();
    this.listRequest = this.evaluations.listForImage(imageId).subscribe((r) => {
      if (r.kind === 'ok') this.evaluated.set(r.evaluations);
    });
  }

  /** Refresh: read the registry again, keeping the current list on screen. */
  refresh(): void {
    const s = this.state();
    if (s.kind === 'ok' && s.refreshing) return;
    this.load(this.ref(), true);
  }

  /** Try again after a failure. */
  retry(): void {
    this.load(this.ref(), this.state().kind === 'ok');
  }

  selectTag(ref: string): void {
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams: { tag: ref },
      replaceUrl: true,
    });
  }

  private load(ref: string, refresh: boolean): void {
    this.request?.unsubscribe();
    this.announcement.set('');
    if (!ref) {
      this.state.set({ kind: 'untagged' });
      return;
    }
    const prev = this.state();
    const kept = refresh && prev.kind === 'ok' ? prev.list : null;
    this.state.set(
      kept ? { kind: 'ok', list: kept, refreshing: true, problem: null } : { kind: 'loading' },
    );
    this.request = this.registry.tags(ref, refresh).subscribe((r) => {
      this.now.set(new Date());
      let problem: UpgradeProblem;
      switch (r.kind) {
        case 'ok':
          this.state.set({ kind: 'ok', list: r.list, refreshing: false, problem: null });
          if (kept) this.announcement.set('Tags refreshed');
          return;
        case 'registry-error':
          problem = { kind: 'registry', error: r.error };
          break;
        case 'invalid-ref':
          problem = { kind: 'server' }; // the page sends tagged refs only
          break;
        default:
          problem = { kind: r.reason };
      }
      this.state.set(
        kept ? { kind: 'ok', list: kept, refreshing: false, problem } : { kind: 'failed', problem },
      );
    });
  }
}

function countTags(groups: readonly GroupView[]): number {
  return groups.reduce((n, g) => n + g.tags.length, 0);
}
