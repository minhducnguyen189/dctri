import { ChangeDetectionStrategy, Component, input } from '@angular/core';

/** Full-viewport layout with one centered fabric card (status, setup, login). */
@Component({
  selector: 'app-centered-card-layout',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <main class="center">
      <section class="card" [attr.aria-busy]="busy() ? 'true' : null" [attr.aria-label]="label()">
        <div class="brand">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true">
            <path d="M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z" />
          </svg>
          dctri
        </div>
        <ng-content />
      </section>
    </main>
  `,
  styles: `
    :host { display: block; min-height: 100vh; }
    .center {
      display: flex; align-items: center; justify-content: center;
      min-height: 100vh; padding: 20px;
    }
    .card {
      width: 100%; max-width: 440px; padding: 26px 28px;
      background-color: var(--card); background-image: var(--felt); background-size: 3px 3px;
      border-radius: var(--radius-md);
      outline: 1.5px dashed var(--stitch); outline-offset: -7px;
      box-shadow: 0 2px 0 rgba(43, 36, 32, 0.12), 0 8px 18px rgba(43, 36, 32, 0.16);
    }
    .brand {
      display: flex; align-items: center; gap: 6px;
      margin: 0 0 14px; font-size: 18px; font-weight: 800;
    }
    .brand svg { color: var(--red); }
  `,
})
export class CenteredCardLayout {
  /** Sets aria-busy on the card while content is loading. */
  readonly busy = input(false);
  readonly label = input<string>();
}
