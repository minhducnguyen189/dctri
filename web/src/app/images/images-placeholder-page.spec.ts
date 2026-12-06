import { TestBed } from '@angular/core/testing';

import { ImagesPlaceholderPage } from './images-placeholder-page';

describe('ImagesPlaceholderPage', () => {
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
});
