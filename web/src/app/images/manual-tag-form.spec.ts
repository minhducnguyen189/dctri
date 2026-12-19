import { ComponentFixture, TestBed } from '@angular/core/testing';

import { ManualTagForm, TAG_ERROR, TAG_HINT } from './manual-tag-form';
import { EVALUATE_LATER } from './tag-group';

describe('ManualTagForm', () => {
  let f: ComponentFixture<ManualTagForm>;
  let el: HTMLElement;
  let emitted: string[];

  function render(inputs: Record<string, unknown> = {}) {
    f = TestBed.createComponent(ManualTagForm);
    for (const [k, v] of Object.entries(inputs)) f.componentRef.setInput(k, v);
    emitted = [];
    f.componentInstance.evaluate.subscribe((t) => emitted.push(t));
    f.detectChanges();
    el = f.nativeElement;
  }

  const input = () => el.querySelector<HTMLInputElement>('input')!;
  function type(value: string) {
    input().value = value;
    input().dispatchEvent(new Event('input'));
    input().dispatchEvent(new Event('blur'));
    f.detectChanges();
  }
  const submit = () => {
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    f.detectChanges();
  };
  const errorText = () => el.querySelector('.errtext')?.textContent?.trim();

  it('asks "Tag not listed?" with a hint, or "Type a tag instead" when prominent', () => {
    render();
    expect(el.querySelector('h2')?.textContent).toBe('Tag not listed?');
    expect(el.querySelector('.hint')?.textContent).toBe(TAG_HINT);
    expect(input().getAttribute('aria-describedby')).toBe('manual-tag-hint');
    expect(el.classList).not.toContain('prominent');
    render({ prominent: true });
    expect(el.querySelector('h2')?.textContent).toBe('Type a tag instead');
    expect(el.classList).toContain('prominent');
  });

  it('checks a typed tag on blur, and links the error to the field', () => {
    render();
    type('1.4 beta');
    expect(errorText()).toBe(TAG_ERROR);
    expect(input().getAttribute('aria-describedby')).toBe('manual-tag-error');
    expect(input().getAttribute('aria-invalid')).toBe('true');
    type('1.27-alpine');
    expect(errorText()).toBeUndefined();
  });

  it('leaves an empty field alone on blur but not on submit', () => {
    render();
    type('');
    expect(errorText()).toBeUndefined();
    submit();
    expect(errorText()).toBe(TAG_ERROR);
  });

  it('trims spaces around the tag', () => {
    render({ evaluateEnabled: true });
    type(' 1.27.3 ');
    expect(input().value).toBe('1.27.3');
    submit();
    expect(emitted).toEqual(['1.27.3']);
  });

  it('keeps Evaluate disabled with a title until story 017, and emits nothing', () => {
    render();
    const btn = el.querySelector<HTMLButtonElement>('button[type=submit]')!;
    expect(btn.getAttribute('aria-disabled')).toBe('true');
    expect(btn.title).toBe(EVALUATE_LATER);
    type('1.25.5');
    submit();
    expect(emitted).toEqual([]);
    expect(errorText()).toBeUndefined();
  });
});
