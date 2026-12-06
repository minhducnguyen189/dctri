import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';

import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
import { RuntimeState } from '../core/runtime/runtime.model';
import { ImagesPlaceholderPage } from './images-placeholder-page';

describe('ImagesPlaceholderPage', () => {
  let state: ReturnType<typeof signal<RuntimeState>>;

  beforeEach(() => {
    state = signal<RuntimeState>({ kind: 'up', info: { runtime: 'docker', version: '27.3.1' } });
    TestBed.configureTestingModule({
      providers: [{ provide: RuntimeStatusService, useValue: { state: state.asReadonly() } }],
    });
  });

  it('shows the heading and the placeholder notice, and focuses the heading', async () => {
    const fixture = TestBed.createComponent(ImagesPlaceholderPage);
    const el = fixture.nativeElement as HTMLElement;
    document.body.appendChild(el);
    await fixture.whenStable();
    expect(el.querySelector('h1')?.textContent).toBe('Images');
    expect(el.querySelector('app-banner')?.textContent?.trim()).toBe(
      'The image list arrives in the next update.',
    );
    expect(document.activeElement).toBe(el.querySelector('h1'));
    el.remove();
  });

  it('says the image list is unavailable while the runtime is down (story 007 AC 4)', async () => {
    state.set({ kind: 'down' });
    const fixture = TestBed.createComponent(ImagesPlaceholderPage);
    const el = fixture.nativeElement as HTMLElement;
    await fixture.whenStable();
    expect(el.querySelector('app-banner')).toBeNull();
    expect(el.querySelector('.unavailable')?.textContent?.trim()).toBe(
      'Image list unavailable until the runtime is reachable.',
    );
  });
});
