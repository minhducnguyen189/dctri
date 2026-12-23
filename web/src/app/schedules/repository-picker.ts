import {
  ChangeDetectionStrategy,
  Component,
  OnInit,
  computed,
  inject,
  input,
  model,
  signal,
} from '@angular/core';
import { MatButton } from '@angular/material/button';

import { ImagesService } from '../core/images/images.service';
import { Banner } from '../shared/banner/banner';

type HostState =
  | { kind: 'loading' }
  | { kind: 'ok'; repositories: ReadonlySet<string> }
  | { kind: 'runtime-down' }
  | { kind: 'failed' };

/**
 * Checkbox list of the repositories on the host. Repositories selected from the
 * start stay listed when they aren't on the host, or when the host can't be read.
 */
@Component({
  selector: 'app-repository-picker',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, MatButton],
  template: `
    @let h = host();
    <fieldset
      [id]="fieldId()"
      tabindex="-1"
      [attr.aria-describedby]="error() ? fieldId() + '-error' : null"
      [attr.aria-busy]="h.kind === 'loading' ? 'true' : null"
    >
      <legend>
        Repositories
        <span class="muted" aria-live="polite">{{ selected().length }} selected</span>
      </legend>
      @switch (h.kind) {
        @case ('runtime-down') {
          <app-banner tone="warn" role="status">
            <strong>Container runtime not reachable.</strong>
            Only the repositories already saved are shown.
          </app-banner>
        }
        @case ('failed') {
          <app-banner tone="err" role="alert">
            <strong>Couldn’t load repositories.</strong>
            <div>
              <button matButton type="button" class="stitched sm retry" (click)="load()">
                Try again
              </button>
            </div>
          </app-banner>
        }
      }
      @if (h.kind === 'loading') {
        <div class="list" [class.err]="!!error()">
          <span class="sr-only">Loading repositories…</span>
          @for (w of [140, 90, 110]; track $index) {
            <div class="check"><span class="skel" [style.width.px]="w"></span></div>
          }
        </div>
      } @else if (options().length > 0) {
        <div class="list" [class.err]="!!error()">
          @for (o of options(); track o.name) {
            <label class="check">
              <input
                class="cb"
                type="checkbox"
                [checked]="selected().includes(o.name)"
                [disabled]="locked()"
                (change)="set(o.name, $any($event.target).checked)"
              />
              <span class="name">{{ o.name }}</span>&ngsp;
              @if (o.missing) {
                <span class="muted">not on this host</span>
              }
            </label>
          }
        </div>
      } @else if (h.kind === 'ok') {
        <div class="list none" [class.err]="!!error()">No tagged images on this host.</div>
      }
      @if (error(); as e) {
        <div class="errtext" [id]="fieldId() + '-error'" role="alert">
          <svg
            width="13"
            height="13"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="3"
            aria-hidden="true"
          >
            <circle cx="12" cy="12" r="9" />
            <path d="M12 8v5M12 16h.01" />
          </svg>
          <span>{{ e }}</span>
        </div>
      }
    </fieldset>
  `,
  styleUrl: './repository-picker.scss',
})
export class RepositoryPicker implements OnInit {
  private readonly images = inject(ImagesService);

  readonly fieldId = input.required<string>();
  readonly selected = model.required<string[]>();
  readonly error = input<string | null>(null);
  /** Saving: the checkboxes are disabled. */
  readonly locked = input(false);

  readonly host = signal<HostState>({ kind: 'loading' });
  /** The selection at the start: listed even when unticked or not on the host. */
  private readonly saved = signal<readonly string[]>([]);

  readonly options = computed(() => {
    const host = this.host();
    const onHost = host.kind === 'ok' ? host.repositories : new Set<string>();
    return [...new Set([...onHost, ...this.saved()])]
      .sort()
      .map((name) => ({ name, missing: host.kind === 'ok' && !onHost.has(name) }));
  });

  ngOnInit(): void {
    this.saved.set(this.selected());
    this.load();
  }

  load(): void {
    this.host.set({ kind: 'loading' });
    this.images.list().subscribe((r) => {
      if (r.kind !== 'ok') {
        this.host.set({ kind: r.kind });
        return;
      }
      const names = r.images.flatMap((image) => image.tags.map((t) => t.repository));
      this.host.set({ kind: 'ok', repositories: new Set(names) });
    });
  }

  set(name: string, on: boolean): void {
    this.selected.update((names) =>
      on ? [...names, name].sort() : names.filter((n) => n !== name),
    );
  }
}
