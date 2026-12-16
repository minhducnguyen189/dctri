import { DatePipe } from '@angular/common';
import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { MatButton } from '@angular/material/button';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Subscription } from 'rxjs';

import { ImageDetail } from '../core/images/images.model';
import { ImagesService } from '../core/images/images.service';
import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
import { stateTone } from '../containers/container-filters';
import { Banner } from '../shared/banner/banner';
import { StatusChip } from '../shared/status-chip/status-chip';
import { formatSize, shortId } from './image-rows';

const REPO_ORDER = new Intl.Collator('en', { numeric: true, sensitivity: 'base' });

export type ImageDetailState =
  | { kind: 'loading' }
  | { kind: 'ok'; image: ImageDetail }
  | { kind: 'not-found' }
  | { kind: 'runtime-down' }
  | { kind: 'error'; reason: 'server' | 'unreachable' };

/**
 * One image (/images/:id, story 009): tags, ID, size, created date and the
 * containers using it. Later stories add scan, history and upgrade tabs here.
 */
@Component({
  selector: 'app-image-detail-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [DatePipe, MatButton, RouterLink, Banner, StatusChip],
  templateUrl: './image-detail-page.html',
  styleUrl: './image-detail-page.scss',
})
export class ImageDetailPage implements AfterViewInit {
  private readonly images = inject(ImagesService);
  private readonly runtime = inject(RuntimeStatusService);
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');
  private request?: Subscription;
  private id = '';

  readonly state = signal<ImageDetailState>({ kind: 'loading' });

  readonly image = computed(() => {
    const s = this.state();
    return s.kind === 'ok' ? s.image : null;
  });
  /** First tag, or the short ID for an untagged image. */
  readonly title = computed(() => {
    const img = this.image();
    if (!img) return '';
    const t = img.tags[0];
    return t ? `${t.repository}:${t.tag}` : shortId(img.id);
  });

  /** The image's distinct repositories, in natural order: one Scan history link each (story 014). */
  readonly repositories = computed(() => {
    const img = this.image();
    if (!img) return [];
    return [...new Set(img.tags.map((t) => t.repository))].sort(REPO_ORDER.compare);
  });

  protected readonly formatSize = formatSize;
  protected readonly shortId = shortId;
  protected readonly stateTone = stateTone;

  constructor() {
    inject(ActivatedRoute)
      .paramMap.pipe(takeUntilDestroyed())
      .subscribe((p) => {
        this.id = p.get('id') ?? '';
        this.load();
      });
    // Story 007 polls while the runtime is down; when it's back, reload.
    effect(() => {
      const up = this.runtime.state().kind === 'up';
      if (up && untracked(this.state).kind === 'runtime-down') untracked(() => this.load());
    });
    inject(DestroyRef).onDestroy(() => this.request?.unsubscribe());
  }

  /** Move focus to the page heading after navigation, as the other pages do. */
  ngAfterViewInit(): void {
    this.heading().nativeElement.focus();
  }

  load(): void {
    this.request?.unsubscribe();
    this.state.set({ kind: 'loading' });
    this.request = this.images.get(this.id).subscribe((r) => {
      switch (r.kind) {
        case 'ok':
          this.state.set({ kind: 'ok', image: r.image });
          break;
        case 'not-found':
        case 'runtime-down':
          this.state.set({ kind: r.kind });
          break;
        default:
          this.state.set({ kind: 'error', reason: r.reason });
      }
    });
  }
}
