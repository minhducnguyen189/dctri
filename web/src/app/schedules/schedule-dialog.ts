import { NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  inject,
  signal,
} from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { MatButton } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { Observable } from 'rxjs';

import {
  Frequency,
  Schedule,
  ScheduleFieldErrors,
  ScheduleInput,
  ScheduleScope,
} from '../core/schedules/schedules.model';
import { SchedulesService } from '../core/schedules/schedules.service';
import { Banner } from '../shared/banner/banner';
import { FieldControl, FormField } from '../shared/form-field/form-field';
import { RepositoryPicker } from './repository-picker';
import { WEEKDAYS } from './schedule-labels';

type Field = keyof ScheduleInput;
/** Top to bottom, so focus goes to the first invalid field on screen. */
const FIELD_ORDER: Field[] = [
  'name',
  'frequency',
  'weekday',
  'time',
  'cron',
  'scope',
  'repositories',
];

export interface ScheduleDialogData {
  /** The schedule to edit; undefined creates one. */
  schedule?: Schedule;
  /** The server's timezone, or null while the list isn't loaded. */
  timezone: string | null;
}

/** 'gone' means the edited schedule had been deleted (404), e.g. from another tab. */
export type ScheduleDialogResult = Schedule | 'gone' | undefined;

export type ScheduleDialogState =
  { kind: 'idle' } | { kind: 'saving' } | { kind: 'error'; reason: 'unreachable' | 'server' };

/**
 * Creates or edits a schedule. Checks only for missing values: the server owns
 * the cron rules. Closes with the saved schedule, or undefined on Cancel/Esc.
 */
@Component({
  selector: 'app-schedule-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NgTemplateOutlet,
    ReactiveFormsModule,
    FormField,
    FieldControl,
    Banner,
    MatButton,
    RepositoryPicker,
  ],
  templateUrl: './schedule-dialog.html',
  styleUrl: './schedule-dialog.scss',
})
export class ScheduleDialog {
  private readonly schedules = inject(SchedulesService);
  private readonly ref = inject<MatDialogRef<ScheduleDialog, ScheduleDialogResult>>(MatDialogRef);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly data = inject<ScheduleDialogData>(MAT_DIALOG_DATA);

  readonly editing = this.data.schedule;
  readonly zone = this.data.timezone
    ? `${this.data.timezone}, the server’s timezone`
    : 'the server’s timezone';
  readonly cronHint = `minute hour day month weekday, for example 0 */6 * * *. Times are in ${
    this.data.timezone ?? 'the server’s timezone'
  }.`;
  protected readonly weekdays = WEEKDAYS;

  /** Holds the hidden fields too, so switching frequency or scope and back keeps them. */
  readonly form = new FormGroup({
    name: control(this.editing?.name ?? ''),
    frequency: control<Frequency>(this.editing?.frequency ?? 'daily'),
    time: control(this.editing?.time || '02:00'),
    weekday: control(this.editing?.weekday ?? 0),
    cron: control(this.editing?.cron ?? ''),
    scope: control<ScheduleScope>(this.editing?.scope ?? 'all'),
    repositories: control<string[]>(this.editing?.repositories ?? []),
    enabled: control(this.editing?.enabled ?? true),
  });
  private readonly value = toSignal(this.form.valueChanges, { initialValue: null });
  /** What Save sends: the fields that are hidden are empty. */
  readonly input = computed(() => {
    this.value();
    return toInput(this.form.getRawValue());
  });

  readonly state = signal<ScheduleDialogState>({ kind: 'idle' });
  readonly saving = computed(() => this.state().kind === 'saving');
  readonly submitted = signal(false);
  private readonly serverErrors = signal<ScheduleFieldErrors>({});
  /** Messages by field. Shown after a submit; each clears once its field changes. */
  readonly errors = computed<ScheduleFieldErrors>(() =>
    this.submitted() ? { ...this.serverErrors(), ...missing(this.input()) } : {},
  );
  /** Stays on once shown, so the picker loads once and keeps its rows. */
  readonly pickerOpened = signal(this.form.controls.scope.value === 'selected');

  constructor() {
    for (const field of FIELD_ORDER) {
      const changes: Observable<unknown> = this.form.controls[field].valueChanges;
      changes.pipe(takeUntilDestroyed()).subscribe(() => {
        if (field === 'scope') this.pickerOpened.set(true);
        this.serverErrors.update(({ [field]: _changed, ...rest }) => rest);
      });
    }
  }

  cancel(): void {
    if (!this.saving()) this.ref.close();
  }

  save(): void {
    if (this.saving()) return;
    this.submitted.set(true);
    this.serverErrors.set({});
    this.state.set({ kind: 'idle' });
    if (this.focusFirstError()) return;

    this.state.set({ kind: 'saving' });
    this.ref.disableClose = true;
    const input = this.input();
    const request = this.editing
      ? this.schedules.update(this.editing.id, input)
      : this.schedules.create(input);
    request.subscribe((result) => {
      this.ref.disableClose = false;
      switch (result.kind) {
        case 'ok':
          this.ref.close(result.schedule);
          return;
        case 'not-found':
          this.ref.close('gone');
          return;
        case 'field-errors':
          this.serverErrors.set(result.fields);
          this.state.set(
            this.focusFirstError() ? { kind: 'idle' } : { kind: 'error', reason: 'server' },
          );
          return;
        case 'unreachable':
          this.state.set({ kind: 'error', reason: 'unreachable' });
          return;
        case 'server-error':
          this.state.set({ kind: 'error', reason: 'server' });
          return;
      }
    });
  }

  /** Focuses the first field with a message. False when there is none. */
  private focusFirstError(): boolean {
    const errors = this.errors();
    const field = FIELD_ORDER.find((f) => errors[f]);
    if (!field) return false;
    queueMicrotask(() => {
      const el = this.host.nativeElement.querySelector<HTMLElement>(`#sc-${field}`);
      const inside = field === 'repositories' ? el?.querySelector<HTMLElement>('input') : null;
      (inside ?? el)?.focus();
    });
    return true;
  }
}

function control<T>(value: T): FormControl<T> {
  return new FormControl<T>(value, { nonNullable: true });
}

function toInput(v: Omit<ScheduleInput, 'weekday'> & { weekday: number }): ScheduleInput {
  return {
    ...v,
    name: v.name.trim(),
    time: v.frequency === 'cron' ? '' : v.time,
    weekday: v.frequency === 'weekly' ? v.weekday : null,
    cron: v.frequency === 'cron' ? v.cron.trim() : '',
    repositories: v.scope === 'selected' ? v.repositories : [],
  };
}

function missing(v: ScheduleInput): ScheduleFieldErrors {
  const out: ScheduleFieldErrors = {};
  if (!v.name) out.name = 'Enter a name';
  if (v.frequency !== 'cron' && !v.time) out.time = 'Enter a time as HH:MM';
  if (v.frequency === 'cron' && !v.cron) out.cron = 'Enter a cron expression';
  if (v.scope === 'selected' && v.repositories.length === 0)
    out.repositories = 'Select at least one repository';
  return out;
}
