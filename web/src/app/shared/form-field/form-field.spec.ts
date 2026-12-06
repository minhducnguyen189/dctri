import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';

import { FieldControl, FormField } from './form-field';

@Component({
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [FormField, FieldControl],
  template: `
    <app-form-field label="Password" fieldId="pw" hint="At least 12 characters" [error]="error()">
      <input appFieldControl type="password" />
    </app-form-field>
  `,
})
class Host {
  readonly error = signal<string | null>(null);
}

describe('FormField', () => {
  async function setup() {
    const fixture = TestBed.createComponent(Host);
    await fixture.whenStable();
    return { fixture, el: fixture.nativeElement as HTMLElement };
  }

  it('links the label and hint to the input', async () => {
    const { el } = await setup();
    const input = el.querySelector('input')!;
    expect(el.querySelector('label')?.getAttribute('for')).toBe('pw');
    expect(input.id).toBe('pw');
    expect(input.getAttribute('aria-describedby')).toBe('pw-hint');
    expect(el.querySelector('#pw-hint')?.textContent).toContain('At least 12 characters');
    expect(input.hasAttribute('aria-invalid')).toBe(false);
  });

  it('replaces the hint with an alert error and marks the input invalid', async () => {
    const { fixture, el } = await setup();
    fixture.componentInstance.error.set('Password must be at least 12 characters');
    await fixture.whenStable();
    const input = el.querySelector('input')!;
    const err = el.querySelector('#pw-error');
    expect(err?.getAttribute('role')).toBe('alert');
    expect(err?.textContent).toContain('Password must be at least 12 characters');
    expect(el.querySelector('#pw-hint')).toBeNull();
    expect(input.getAttribute('aria-describedby')).toBe('pw-error');
    expect(input.getAttribute('aria-invalid')).toBe('true');
    expect(el.querySelector('.control')?.classList.contains('err')).toBe(true);
  });
});
