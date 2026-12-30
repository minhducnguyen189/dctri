import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  input,
  model,
  viewChild,
} from '@angular/core';

/** The search field above a table: filters as you type; Escape or × clears it. */
@Component({
  selector: 'app-search-box',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <svg
      width="16"
      height="16"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      stroke-width="2"
      aria-hidden="true"
    >
      <circle cx="11" cy="11" r="6.5" />
      <path d="M16 16l4.5 4.5" />
    </svg>
    <input
      #field
      type="search"
      [placeholder]="placeholder() || label()"
      [attr.aria-label]="label()"
      autocomplete="off"
      spellcheck="false"
      [value]="query()"
      [disabled]="disabled()"
      (input)="query.set(field.value)"
      (keydown.escape)="clear()"
    />
    @if (query()) {
      <button type="button" class="x" [attr.aria-label]="clearLabel()" (click)="clear()">
        <svg
          width="14"
          height="14"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2.5"
          aria-hidden="true"
        >
          <path d="M6 6l12 12M18 6L6 18" />
        </svg>
      </button>
    }
  `,
  styles: `
    :host {
      display: flex;
      align-items: center;
      gap: 8px;
      width: 300px;
      max-width: 100%;
      min-height: 44px;
      padding: 0 2px 0 12px;
      border: 1.5px solid var(--line);
      border-radius: 10px;
      background: var(--input);
      color: var(--muted);
    }
    :host:has(input:focus) {
      outline: 3px solid var(--ink);
      outline-offset: 2px;
    }
    svg {
      flex: none;
    }
    input {
      flex: 1;
      min-width: 0;
      height: 40px;
      padding: 0;
      border: 0;
      background: transparent;
      color: var(--ink);
      font: inherit;
      font-size: 14px;
      text-overflow: ellipsis;
    }
    input:focus {
      outline: none; /* the host draws the ring */
    }
    input::placeholder {
      color: var(--muted);
      opacity: 1;
    }
    input::-webkit-search-cancel-button {
      display: none; /* our own × button */
    }
    input:disabled {
      opacity: 0.6;
    }
    .x {
      display: flex;
      flex: none;
      align-items: center;
      justify-content: center;
      width: 40px;
      height: 40px;
      padding: 0;
      border: 0;
      border-radius: 8px;
      background: transparent;
      color: var(--muted);
      cursor: pointer;
    }
    .x:hover {
      color: var(--ink);
    }
    .x:focus-visible {
      outline: 2px solid var(--ink);
      outline-offset: -4px;
    }
    @media (max-width: 640px) {
      :host {
        width: 100%;
      }
      input {
        font-size: 16px; /* smaller text makes iOS zoom in on focus */
      }
    }
  `,
})
export class SearchBox {
  /** The accessible name, and the placeholder unless that is set. */
  readonly label = input.required<string>();
  readonly placeholder = input('');
  readonly query = model('');
  readonly disabled = input(false);

  private readonly field = viewChild.required<ElementRef<HTMLInputElement>>('field');
  /** Unique per box, as a page can have several. */
  protected readonly clearLabel = computed(() => `Clear: ${this.label()}`);

  focus(): void {
    this.field().nativeElement.focus();
  }

  /** Empties the box and keeps focus in it. */
  clear(): void {
    this.query.set('');
    this.focus();
  }
}
