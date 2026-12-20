import { DatePipe, NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { MatButton } from '@angular/material/button';
import { ActivatedRoute, Router } from '@angular/router';
import { Subscription, map } from 'rxjs';

import { RegistryError, TagList } from '../core/registry/registry.model';
import { RegistryService } from '../core/registry/registry.service';
import { relativeTime } from '../scans/scan-time';
import { Banner } from '../shared/banner/banner';
import { FieldControl, FormField } from '../shared/form-field/form-field';
import { ImageContext } from './image-context';
import { ManualTagForm } from './manual-tag-form';
import { TagGroup } from './tag-group';
import { canRetry, fetchErrorReason, versionLines } from './upgrade-messages';

/** Why tags are missing or stale: the registry's answer, or dctri's own API failing. */
export type UpgradeProblem =
  { kind: 'registry'; error: RegistryError } | { kind: 'server' } | { kind: 'unreachable' };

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
 * tag. The Evaluate buttons are disabled until story 017.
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
  ],
  templateUrl: './image-upgrade-tab.html',
  styleUrl: './image-upgrade-tab.scss',
})
export class ImageUpgradeTab {
  private readonly registry = inject(RegistryService);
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

  readonly state = signal<UpgradeTabState>({ kind: 'loading' });
  /** Polite announcement after a refresh. */
  readonly announcement = signal('');
  private readonly now = signal(new Date());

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

  protected readonly fetchErrorReason = fetchErrorReason;
  protected readonly canRetry = canRetry;

  constructor() {
    effect(() => {
      const ref = this.ref();
      untracked(() => this.load(ref, false));
    });
    const tick = setInterval(() => this.now.set(new Date()), MINUTE);
    inject(DestroyRef).onDestroy(() => {
      clearInterval(tick);
      this.request?.unsubscribe();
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
