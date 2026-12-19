import { ChangeDetectionStrategy, Component, input, output, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { MatButton } from '@angular/material/button';

import { TAG_PATTERN } from '../core/registry/registry.model';
import { FieldControl, FormField } from '../shared/form-field/form-field';
import { EVALUATE_LATER } from './tag-group';

export const TAG_ERROR = 'Enter a valid tag, such as 1.27.3 or 1.27-alpine.';
export const TAG_HINT = 'Letters, digits, “.”, “_” and “-”; up to 128 characters.';

/**
 * "Tag not listed?" on the Upgrade tab (story 016 AC 4): one tag field,
 * checked against the OCI tag grammar on blur and on submit, and an Evaluate
 * button that story 017 enables. Prominent when the registry couldn't be read.
 */
@Component({
  selector: 'app-manual-tag-form',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, MatButton, FormField, FieldControl],
  host: { '[class.prominent]': 'prominent()' },
  template: `
    <h2>{{ prominent() ? 'Type a tag instead' : 'Tag not listed?' }}</h2>
    <form class="row" [formGroup]="form" (ngSubmit)="submit()" novalidate>
      <app-form-field label="Tag" fieldId="manual-tag" [hint]="hint" [error]="error()">
        <input
          appFieldControl
          formControlName="tag"
          type="text"
          placeholder="e.g. 1.27.3"
          autocapitalize="none"
          autocomplete="off"
          spellcheck="false"
          (blur)="onBlur()"
        />
      </app-form-field>
      <button
        matButton="filled"
        type="submit"
        class="go"
        [disabled]="!evaluateEnabled()"
        [disabledInteractive]="true"
        [title]="evaluateEnabled() ? '' : evaluateLater"
      >
        Evaluate
      </button>
    </form>
  `,
  styles: `
    :host {
      display: block;
      margin-top: 6px;
      padding: 14px 18px 4px;
      background-color: var(--card);
      background-image: var(--felt);
      background-size: 3px 3px;
      border-radius: var(--radius-md);
      outline: 1.5px dashed var(--stitch);
      outline-offset: -7px;
      box-shadow:
        0 2px 0 rgba(43, 36, 32, 0.12),
        0 8px 18px rgba(43, 36, 32, 0.16);
    }
    :host(.prominent) {
      outline: 2px dashed var(--ink);
    }
    h2 {
      margin: 0;
      font-size: 15px;
      font-weight: 800;
    }
    .row {
      display: flex;
      align-items: flex-start;
      gap: 10px;
      flex-wrap: wrap;
      margin-top: 8px;
    }
    app-form-field {
      width: 300px;
      max-width: 100%;
    }
    /* Same as .field-control in shared/form-field/_form-controls.scss. */
    input {
      flex: 1;
      min-width: 0;
      padding: 0 12px;
      border: 0;
      border-radius: 10px;
      background: transparent;
      color: var(--ink);
      font-family: var(--font-mono);
      font-size: 14px;
    }
    input:focus {
      outline: none;
    }
    .go {
      margin-top: 24px;
    }
    .go[aria-disabled='true'] {
      opacity: 0.45;
      box-shadow: none;
      cursor: not-allowed;
    }
  `,
})
export class ManualTagForm {
  readonly prominent = input(false);
  /** Story 017 turns this on. */
  readonly evaluateEnabled = input(false);
  readonly evaluate = output<string>();

  readonly tag = new FormControl('', {
    nonNullable: true,
    validators: [Validators.required, Validators.pattern(TAG_PATTERN)],
  });
  readonly form = new FormGroup({ tag: this.tag });
  readonly error = signal<string | null>(null);
  protected readonly hint = TAG_HINT;
  protected readonly evaluateLater = EVALUATE_LATER;

  /** Check a typed tag when leaving the field; an empty field isn't an error yet. */
  onBlur(): void {
    if (this.tag.value !== this.tag.value.trim()) this.tag.setValue(this.tag.value.trim());
    this.error.set(this.tag.value === '' || this.tag.valid ? null : TAG_ERROR);
  }

  submit(): void {
    this.tag.setValue(this.tag.value.trim());
    if (this.tag.invalid) {
      this.error.set(TAG_ERROR);
      return;
    }
    this.error.set(null);
    if (this.evaluateEnabled()) this.evaluate.emit(this.tag.value);
  }
}
