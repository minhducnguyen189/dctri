import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';

import { Severity } from '../core/scans/scans.model';
import { SeverityTile } from './severity-tile';

@Component({
  imports: [SeverityTile],
  template: `<button
    appSeverityTile
    [severity]="severity()"
    [count]="count()"
    [pressed]="pressed()"
    (toggle)="toggled.push($event)"
  ></button>`,
})
class Host {
  severity = signal<Severity>('CRITICAL');
  count = signal(3);
  pressed = signal(false);
  toggled: Severity[] = [];
}

describe('SeverityTile', () => {
  function render(over: { count?: number; pressed?: boolean } = {}) {
    const fixture = TestBed.createComponent(Host);
    if (over.count !== undefined) fixture.componentInstance.count.set(over.count);
    if (over.pressed !== undefined) fixture.componentInstance.pressed.set(over.pressed);
    fixture.detectChanges();
    const button = (fixture.nativeElement as HTMLElement).querySelector('button')!;
    return { fixture, button, host: fixture.componentInstance };
  }

  it('is a button named after its severity and count', () => {
    const { button } = render();
    expect(button.getAttribute('type')).toBe('button');
    expect(button.getAttribute('aria-label')).toBe('Critical: 3 CVEs. Show only critical');
    expect(button.querySelector('.sev.critical')?.textContent?.trim()).toBe('CRITICAL');
    expect(button.querySelector('b')?.textContent?.trim()).toBe('3');
  });

  it('follows pressed with aria-pressed and the Filtering hint', () => {
    const { fixture, button, host } = render();
    expect(button.getAttribute('aria-pressed')).toBe('false');
    expect(button.querySelector('.hint')).toBeNull();
    host.pressed.set(true);
    fixture.detectChanges();
    expect(button.getAttribute('aria-pressed')).toBe('true');
    expect(button.querySelector('.hint')?.textContent).toContain('Filtering');
  });

  it('emits toggle on click', () => {
    const { button, host } = render();
    button.click();
    expect(host.toggled).toEqual(['CRITICAL']);
  });

  it('disables a zero count and does not emit', () => {
    const { button, host } = render({ count: 0 });
    expect(button.getAttribute('aria-disabled')).toBe('true');
    expect(button.querySelector('.sev.zero')).not.toBeNull();
    button.click();
    expect(host.toggled).toEqual([]);
  });

  it('lets a pressed zero tile be cleared', () => {
    const { button, host } = render({ count: 0, pressed: true });
    expect(button.getAttribute('aria-disabled')).toBeNull();
    button.click();
    expect(host.toggled).toEqual(['CRITICAL']);
  });
});
