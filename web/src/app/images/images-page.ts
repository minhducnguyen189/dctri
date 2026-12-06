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
import { MatButton } from '@angular/material/button';
import { RouterLink } from '@angular/router';
import { Subscription } from 'rxjs';

import { imageRouteId } from '../core/images/images.model';
import { ImagesService } from '../core/images/images.service';
import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
import { Banner } from '../shared/banner/banner';
import { ImageRow, filterRows, formatSize, toRows } from './image-rows';

export type ImagesState =
  | { kind: 'loading' }
  | { kind: 'ok'; rows: ImageRow[] }
  | { kind: 'runtime-down' }
  | { kind: 'error'; reason: 'server' | 'unreachable' };

/** What the content area shows once the list has loaded. */
export type ImagesView = 'empty' | 'only-untagged' | 'no-match' | 'table';

/**
 * Every image on the host (story 008): one row per repository:tag, untagged
 * images behind "Show untagged", and a search that filters as you type.
 * Everything after the one GET /api/images happens in the browser.
 */
@Component({
  selector: 'app-images-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [DatePipe, MatButton, RouterLink, Banner],
  templateUrl: './images-page.html',
  styleUrl: './images-page.scss',
})
export class ImagesPage implements AfterViewInit {
  private readonly images = inject(ImagesService);
  private readonly runtime = inject(RuntimeStatusService);
  private readonly heading = viewChild.required<ElementRef<HTMLElement>>('heading');
  private readonly search = viewChild<ElementRef<HTMLInputElement>>('search');
  private request?: Subscription;

  readonly state = signal<ImagesState>({ kind: 'loading' });
  /** A reload is in flight while the old rows stay on screen. */
  readonly refreshing = signal(false);
  readonly query = signal('');
  readonly showUntagged = signal(false);

  readonly loading = computed(() => this.state().kind === 'loading');
  readonly rows = computed(() => {
    const s = this.state();
    return s.kind === 'ok' ? s.rows : [];
  });
  readonly visibleRows = computed(() => filterRows(this.rows(), this.query(), this.showUntagged()));
  readonly untaggedCount = computed(() => this.rows().filter((r) => r.untagged).length);
  readonly taggedCount = computed(() => this.rows().length - this.untaggedCount());
  readonly searching = computed(() => this.query().trim() !== '');

  readonly view = computed<ImagesView>(() => {
    if (this.rows().length === 0) return 'empty';
    if (this.taggedCount() === 0 && !this.showUntagged() && !this.searching())
      return 'only-untagged';
    return this.visibleRows().length === 0 ? 'no-match' : 'table';
  });

  /** "4 images · 1 untagged hidden", or "1 of 4 images" while searching. */
  readonly countText = computed(() => {
    const shown = this.showUntagged() ? this.rows().length : this.taggedCount();
    if (this.searching()) return `${this.visibleRows().length} of ${plural(shown, 'image')}`;
    const hidden = this.showUntagged() ? 0 : this.untaggedCount();
    return hidden > 0
      ? `${plural(shown, 'image')} · ${hidden} untagged hidden`
      : plural(shown, 'image');
  });

  protected readonly formatSize = formatSize;
  protected readonly imageRouteId = imageRouteId;

  constructor() {
    this.load();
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

  /** Load the list. With rows on screen (Refresh), keep them until the answer arrives. */
  load(): void {
    this.request?.unsubscribe();
    if (this.state().kind === 'ok') this.refreshing.set(true);
    else this.state.set({ kind: 'loading' });
    this.request = this.images.list().subscribe((r) => {
      this.refreshing.set(false);
      switch (r.kind) {
        case 'ok':
          this.state.set({ kind: 'ok', rows: toRows(r.images) });
          break;
        case 'runtime-down':
          this.state.set({ kind: 'runtime-down' });
          break;
        default:
          this.state.set({ kind: 'error', reason: r.reason });
      }
    });
  }

  refresh(): void {
    if (this.refreshing() || this.loading()) return;
    this.load();
  }

  onSearch(value: string): void {
    this.query.set(value);
  }

  /** Clear search and put focus back in the box. */
  clearSearch(): void {
    this.query.set('');
    this.search()?.nativeElement.focus();
  }
}

function plural(n: number, word: string): string {
  return `${n} ${word}${n === 1 ? '' : 's'}`;
}
