import { ChangeDetectionStrategy, Component, Directive, computed, inject, input } from '@angular/core';

/**
 * Label + projected control + hint or error, with the ids and ARIA wired up.
 * Mark the input inside with `appFieldControl`; it gets the id, aria-describedby
 * and aria-invalid. When there is an error it replaces the hint.
 */
@Component({
  selector: 'app-form-field',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <label class="label" [for]="fieldId()">{{ label() }}</label>
    <div class="control" [class.err]="!!error()"><ng-content /></div>
    @if (error(); as error) {
      <div class="errtext" [id]="errorId()" role="alert">
        <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" aria-hidden="true">
          <circle cx="12" cy="12" r="9" /><path d="M12 8v5M12 16h.01" />
        </svg>
        <span>{{ error }}</span>
      </div>
    } @else if (hint()) {
      <div class="hint" [id]="hintId()">{{ hint() }}</div>
    }
  `,
  styles: `
    :host { display: block; margin-bottom: 14px; }
    .label { display: block; margin-bottom: 5px; font-size: 13px; font-weight: 800; color: var(--ink); }
    .control {
      display: flex; align-items: stretch; min-height: 44px;
      border: 1.5px solid var(--line); border-radius: 10px;
      background: var(--input); color: var(--ink);
    }
    .control:focus-within { outline: 3px solid var(--ink); outline-offset: 2px; }
    .control.err { border: 2px solid var(--red); }
    .hint { margin-top: 4px; font-size: 12.5px; color: var(--muted); }
    .errtext {
      display: flex; align-items: center; gap: 5px; margin-top: 4px;
      font-size: 12.5px; font-weight: 800; color: var(--red-t);
    }
    .errtext svg { flex: none; }
  `,
})
export class FormField {
  readonly label = input.required<string>();
  readonly fieldId = input.required<string>();
  readonly hint = input<string>();
  /** Error message to show; null/undefined shows the hint instead. */
  readonly error = input<string | null>();

  readonly hintId = computed(() => `${this.fieldId()}-hint`);
  readonly errorId = computed(() => `${this.fieldId()}-error`);
  readonly describedBy = computed(() => (this.error() ? this.errorId() : this.hint() ? this.hintId() : null));
}

/** Marks the control inside an app-form-field and wires its id and ARIA. */
@Directive({
  selector: '[appFieldControl]',
  host: {
    class: 'field-control',
    '[id]': 'field.fieldId()',
    '[attr.aria-describedby]': 'field.describedBy()',
    '[attr.aria-invalid]': 'field.error() ? "true" : null',
  },
})
export class FieldControl {
  protected readonly field = inject(FormField);
}
