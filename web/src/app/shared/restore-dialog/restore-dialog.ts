import { DOCUMENT, DatePipe } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  OnDestroy,
  afterNextRender,
  computed,
  inject,
  signal,
} from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { Subscription } from 'rxjs';

import {
  ApplyResult,
  RejectedBackup,
  RestoreSource,
  StagedBackup,
  UploadEvent,
} from '../../core/backup/restore.model';
import { RestoreService } from '../../core/backup/restore.service';
import { Banner } from '../banner/banner';
import { FieldControl, FormField } from '../form-field/form-field';

export interface RestoreDialogData {
  source: RestoreSource;
}

/** 'already-set-up': someone created an account meanwhile. undefined: nothing changed. */
export type RestoreDialogResult = 'restored' | 'already-set-up' | undefined;

type FailureReason =
  | Extract<UploadEvent, { kind: 'failed' }>['reason']
  | Extract<ApplyResult, { kind: 'failed' }>['reason'];

type State =
  | { kind: 'choose' }
  | { kind: 'uploading'; percent: number }
  | { kind: 'checking' }
  | { kind: 'confirm'; backup: StagedBackup }
  | { kind: 'restoring'; backup: StagedBackup }
  | RejectedBackup
  /** retry repeats the step that failed; without it the file is chosen again. */
  | { kind: 'failed'; reason: FailureReason; retry?: () => void }
  | { kind: 'lost' };

/** What to type to confirm: exactly this. */
const CONFIRM = 'RESTORE';

/** Restores a backup (story 025): choose a file, let the server check it, confirm. */
@Component({
  selector: 'app-restore-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, DatePipe, FieldControl, FormField, MatButton],
  templateUrl: './restore-dialog.html',
  styleUrl: './restore-dialog.scss',
})
export class RestoreDialog implements OnDestroy {
  private readonly restores = inject(RestoreService);
  private readonly ref = inject<MatDialogRef<RestoreDialog, RestoreDialogResult>>(MatDialogRef);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);
  private readonly window = inject(DOCUMENT).defaultView;
  protected readonly source = inject<RestoreDialogData>(MAT_DIALOG_DATA).source;

  protected readonly state = signal<State>({ kind: 'choose' });
  protected readonly filename = signal('');
  protected readonly typed = signal('');
  protected readonly matches = computed(() => this.typed() === CONFIRM);
  private upload?: Subscription;

  /** Closing the dialog cancels an upload. */
  ngOnDestroy(): void {
    this.upload?.unsubscribe();
  }

  protected chosen(input: HTMLInputElement): void {
    const file = input.files?.[0];
    input.value = ''; // so that choosing the same file again is a change
    if (file) this.send(file);
  }

  protected cancel(): void {
    if (this.state().kind !== 'restoring') this.ref.close();
  }

  protected confirm(): void {
    const s = this.state();
    if (s.kind === 'confirm' && this.matches()) this.apply(s.backup);
  }

  protected reload(): void {
    this.window?.location.reload();
  }

  private send(file: File): void {
    this.filename.set(file.name);
    this.typed.set('');
    this.show({ kind: 'uploading', percent: 0 }, '.cancel');
    this.upload = this.restores.upload(this.source, file).subscribe((e) => {
      switch (e.kind) {
        case 'progress':
          this.state.set(
            e.percent < 100 ? { kind: 'uploading', percent: e.percent } : { kind: 'checking' },
          );
          return;
        case 'ready': {
          const { id, appVersion, createdAt } = e;
          this.show(
            { kind: 'confirm', backup: { id, appVersion, createdAt } },
            'input.field-control',
          );
          return;
        }
        case 'already-set-up':
          this.ref.close('already-set-up');
          return;
        case 'rejected':
          this.show(e, '.next');
          return;
        case 'failed':
          this.show(
            { ...e, retry: e.reason === 'busy' ? () => this.send(file) : undefined },
            '.next',
          );
          return;
      }
    });
  }

  private apply(backup: StagedBackup): void {
    this.state.set({ kind: 'restoring', backup });
    this.ref.disableClose = true;
    this.restores.apply(this.source, backup.id).subscribe((r) => {
      this.ref.disableClose = false;
      switch (r.kind) {
        case 'restored':
        case 'already-set-up':
          this.ref.close(r.kind);
          return;
        case 'lost':
          this.show(r, '.next');
          return;
        case 'failed': {
          // The server still has the upload after these two.
          const again = r.reason === 'upgrade-running' || r.reason === 'busy';
          this.show({ ...r, retry: again ? () => this.apply(backup) : undefined }, '.next');
          return;
        }
      }
    });
  }

  /** Changes the state and moves the focus, whose element may be gone. */
  private show(state: State, focus: string): void {
    this.state.set(state);
    afterNextRender(() => this.host.nativeElement.querySelector<HTMLElement>(focus)?.focus(), {
      injector: this.injector,
    });
  }
}
