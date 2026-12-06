import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  inject,
  signal,
  viewChild,
} from '@angular/core';

import { Banner } from '../shared/banner/banner';
import { ChangePasswordForm } from '../shared/change-password-form/change-password-form';

/** Settings → Password: any signed-in user replaces their own password. */
@Component({
  selector: 'app-password-settings-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, ChangePasswordForm],
  templateUrl: './password-settings-page.html',
  styleUrl: './password-settings-page.scss',
})
export class PasswordSettingsPage {
  private readonly injector = inject(Injector);
  private readonly form = viewChild.required(ChangePasswordForm);
  private readonly banner = viewChild('done', { read: ElementRef<HTMLElement> });

  /** The last submit changed the password; shown until the next submit. */
  readonly changed = signal(false);

  onSubmitted(): void {
    this.changed.set(false);
  }

  /** The server signed out the other sessions; this one stays. Clear the form and say so. */
  onChanged(): void {
    this.form().reset();
    this.changed.set(true);
    // The banner only exists after the next render; focus it then so screen readers announce it.
    afterNextRender(() => this.banner()?.nativeElement.focus(), { injector: this.injector });
  }
}
