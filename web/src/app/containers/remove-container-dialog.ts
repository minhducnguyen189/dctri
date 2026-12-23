import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';

import { ContainerRow } from '../core/containers/containers.model';
import { ContainersService } from '../core/containers/containers.service';
import { Banner } from '../shared/banner/banner';
import { FieldControl, FormField } from '../shared/form-field/form-field';

export interface RemoveContainerDialogData {
  container: ContainerRow;
}

/**
 * 'removed': done. 'gone': it no longer existed (404). 'failed': closed after
 * an error, so the page refreshes. 'runtime-down': the page shows its own
 * state. undefined: Cancel/Esc before trying.
 */
export type RemoveContainerDialogResult =
  'removed' | 'gone' | 'failed' | 'runtime-down' | undefined;

export type RemoveContainerState =
  | { kind: 'confirm' }
  | { kind: 'removing' }
  | { kind: 'error'; reason: 'runtime-error'; message: string }
  | { kind: 'error'; reason: 'running' | 'upgrading' | 'self' | 'server' | 'unreachable' };

/** Opened from a row's Remove (story 019, AC 3): type the name to confirm. */
@Component({
  selector: 'app-remove-container-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, MatButton, FormField, FieldControl],
  templateUrl: './remove-container-dialog.html',
  styleUrl: './remove-container-dialog.scss',
})
export class RemoveContainerDialog {
  private readonly containers = inject(ContainersService);
  private readonly ref =
    inject<MatDialogRef<RemoveContainerDialog, RemoveContainerDialogResult>>(MatDialogRef);
  readonly container = inject<RemoveContainerDialogData>(MAT_DIALOG_DATA).container;

  readonly state = signal<RemoveContainerState>({ kind: 'confirm' });
  readonly typed = signal('');
  /** Exact match: case-sensitive, nothing trimmed. */
  readonly matches = computed(() => this.typed() === this.container.name);

  cancel(): void {
    const s = this.state();
    if (s.kind === 'removing') return;
    if (s.kind === 'error') this.ref.close('failed');
    else this.ref.close();
  }

  confirm(): void {
    if (this.state().kind === 'removing' || !this.matches()) return;
    this.state.set({ kind: 'removing' });
    this.ref.disableClose = true;
    this.containers.act(this.container.id, 'remove').subscribe((r) => {
      this.ref.disableClose = false;
      switch (r.kind) {
        case 'ok':
          this.ref.close('removed');
          return;
        case 'not-found':
          this.ref.close('gone');
          return;
        case 'runtime-down':
          this.ref.close('runtime-down');
          return;
        case 'runtime-error':
          this.state.set({ kind: 'error', reason: 'runtime-error', message: r.message });
          return;
        case 'running':
        case 'upgrading':
        case 'self':
          this.state.set({ kind: 'error', reason: r.kind });
          return;
        case 'failed':
          this.state.set({ kind: 'error', reason: r.reason });
          return;
      }
    });
  }
}
