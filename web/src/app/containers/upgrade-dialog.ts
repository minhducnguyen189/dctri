import { DatePipe, NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  afterRenderEffect,
  computed,
  inject,
  signal,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { MatButton } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { Router } from '@angular/router';

import { ContainerRow } from '../core/containers/containers.model';
import { imageRouteId } from '../core/images/images.model';
import {
  Upgrade,
  UpgradeBlock,
  UpgradeProblem,
  UpgradeSource,
} from '../core/upgrades/upgrades.model';
import { UpgradesService } from '../core/upgrades/upgrades.service';
import { Banner } from '../shared/banner/banner';
import {
  blockedText,
  consequences,
  emptyTitle,
  loadProblemText,
  problemText,
  severePills,
} from './upgrade-messages';

export interface UpgradeDialogData {
  container: ContainerRow;
}

/**
 * 'started': the row now shows progress. 'gone': the container no longer
 * exists (404). 'runtime-down': the page shows its own state. undefined:
 * closed without starting.
 */
export type UpgradeDialogResult =
  { kind: 'started'; upgrade: Upgrade } | { kind: 'gone' } | { kind: 'runtime-down' } | undefined;

export type UpgradeDialogState =
  | { kind: 'loading' }
  | { kind: 'load-error'; problem: UpgradeProblem }
  | { kind: 'empty'; source: UpgradeSource }
  | { kind: 'blocked'; source: UpgradeSource; block: UpgradeBlock }
  /** problem: why the last attempt wasn't started; label: the image it was for. */
  | { kind: 'choose'; source: UpgradeSource; problem?: UpgradeProblem; label?: string }
  | { kind: 'starting'; source: UpgradeSource };

/**
 * Opened from a row's Upgrade (story 021): choose another build of the
 * container's repository that is already on the host, see what happens to the
 * container, and start. The upgrade itself runs on the server.
 */
@Component({
  selector: 'app-upgrade-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, DatePipe, MatButton, NgTemplateOutlet],
  templateUrl: './upgrade-dialog.html',
  styleUrl: './upgrade-dialog.scss',
})
export class UpgradeDialog {
  private readonly upgrades = inject(UpgradesService);
  private readonly router = inject(Router);
  private readonly destroyed = inject(DestroyRef);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly ref = inject<MatDialogRef<UpgradeDialog, UpgradeDialogResult>>(MatDialogRef);
  readonly container = inject<UpgradeDialogData>(MAT_DIALOG_DATA).container;

  readonly state = signal<UpgradeDialogState>({ kind: 'loading' });
  /** The ref of the chosen option. */
  readonly chosen = signal('');

  readonly source = computed(() => {
    const s = this.state();
    return s.kind === 'loading' || s.kind === 'load-error' ? null : s.source;
  });
  readonly option = computed(() => this.source()?.options.find((o) => o.ref === this.chosen()));
  /** compose up would undo the upgrade, unless it is the same tag pulled again (AC 4). */
  readonly composeWarning = computed(
    () => !!this.source()?.composeProject && !this.option()?.sameTag,
  );
  /** The repository to look for, before the options have loaded. */
  readonly repository = this.container.image
    .slice(this.container.image.lastIndexOf('/') + 1)
    .replace(/[:@].*$/, '');
  readonly problem = computed(() => {
    const s = this.state();
    const name = this.container.name;
    if (s.kind === 'load-error') return loadProblemText(s.problem, name);
    if (s.kind === 'choose' && s.problem) return problemText(s.problem, name, s.label ?? '');
    return null;
  });

  protected readonly blockedText = blockedText;
  protected readonly consequences = consequences;
  protected readonly emptyTitle = emptyTitle;
  protected readonly severePills = severePills;

  constructor() {
    this.load();
    let choosing = false;
    afterRenderEffect(() => {
      const kind = this.state().kind;
      const first = kind === 'choose' && !choosing;
      choosing = kind === 'choose' || kind === 'starting';
      this.placeFocus(first);
    });
  }

  /**
   * Focus the chosen image when the choices first appear, unless the user has
   * already moved to a button. Otherwise only step
   * in when a control that went away or was disabled had the focus.
   */
  private placeFocus(first: boolean): void {
    const el = this.host.nativeElement;
    const focused = el.ownerDocument.activeElement;
    const lost = !focused || focused === el.ownerDocument.body;
    if (first && !el.contains(focused))
      el.querySelector<HTMLInputElement>('input:checked')?.focus();
    else if (lost && this.state().kind !== 'loading')
      el.querySelector<HTMLElement>('button.go, button.close:only-child')?.focus();
  }

  /** Load the choices; problem is shown above them when an attempt just failed. */
  load(problem?: UpgradeProblem, label?: string): void {
    if (!problem) this.state.set({ kind: 'loading' });
    this.upgrades
      .options(this.container.id)
      .pipe(takeUntilDestroyed(this.destroyed))
      .subscribe((r) => {
        switch (r.kind) {
          case 'gone':
          case 'runtime-down':
            this.finish(r);
            return;
          case 'problem':
            this.state.set({ kind: 'load-error', problem: r.problem });
            return;
          case 'ok':
            this.show(r.source, problem, label);
        }
      });
  }

  private show(source: UpgradeSource, problem?: UpgradeProblem, label?: string): void {
    if (source.blocked) {
      this.state.set({ kind: 'blocked', source, block: source.blocked });
      return;
    }
    if (source.options.length === 0) {
      this.state.set({ kind: 'empty', source });
      return;
    }
    // Newest first, so the first is preselected; a reload keeps the choice.
    if (!source.options.some((o) => o.ref === this.chosen())) {
      this.chosen.set(source.options[0].ref);
    }
    this.state.set({ kind: 'choose', source, problem, label });
  }

  start(): void {
    const s = this.state();
    const option = this.option();
    if (s.kind !== 'choose' || !option) return;
    this.state.set({ kind: 'starting', source: s.source });
    this.ref.disableClose = true;
    this.upgrades.start(this.container.id, option.ref, option.imageId).subscribe((r) => {
      this.ref.disableClose = false;
      switch (r.kind) {
        case 'ok':
          this.finish({ kind: 'started', upgrade: r.upgrade });
          return;
        case 'gone':
        case 'runtime-down':
          this.finish(r);
          return;
        case 'blocked':
          this.state.set({ kind: 'blocked', source: s.source, block: r.block });
          return;
        case 'problem':
          if (r.problem.kind === 'image-changed') this.load(r.problem, option.label);
          else this.state.set({ kind: 'choose', source: s.source, problem: r.problem });
      }
    });
  }

  close(): void {
    if (this.state().kind !== 'starting') this.ref.close();
  }

  /** The empty state's way out: the image's Upgrade tab, where a tag can be pulled. */
  findTag(): void {
    const imageId = this.source()?.imageId;
    if (!imageId) return;
    this.ref.close();
    void this.router.navigate(['/images', imageRouteId(imageId), 'upgrade']);
  }

  private finish(r: UpgradeDialogResult): void {
    this.ref.close(r);
  }
}
