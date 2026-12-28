import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { Subject } from 'rxjs';

import { PruneImagesResult } from '../core/images/images.model';
import { ImagesService } from '../core/images/images.service';
import { PruneImagesDialog, PruneImagesDialogData } from './prune-images-dialog';
import { UnusedImage } from './unused-images';

const image = (id: string, ...names: string[]): UnusedImage => ({
  id,
  shortId: id,
  names,
  tagged: false,
  size: 1_000_000,
});

describe('PruneImagesDialog', () => {
  let ref: { close: ReturnType<typeof vi.fn>; disableClose: boolean };
  let pending: Subject<PruneImagesResult>;
  let prune: ReturnType<typeof vi.fn>;
  let fixture: ComponentFixture<PruneImagesDialog>;
  let el: HTMLElement;

  function render(data: PruneImagesDialogData) {
    ref = { close: vi.fn(), disableClose: false };
    prune = vi.fn(() => (pending = new Subject<PruneImagesResult>()));
    TestBed.configureTestingModule({
      imports: [PruneImagesDialog],
      providers: [
        { provide: MatDialogRef, useValue: ref },
        { provide: MAT_DIALOG_DATA, useValue: data },
        { provide: ImagesService, useValue: { prune } },
      ],
    });
    fixture = TestBed.createComponent(PruneImagesDialog);
    el = fixture.nativeElement as HTMLElement;
    fixture.detectChanges();
  }
  const click = (cls: string) => {
    el.querySelector<HTMLButtonElement>(`button.${cls}`)!.click();
    fixture.detectChanges();
  };
  const text = () => el.textContent!.replace(/\s+/g, ' ');

  it('says what goes, and prunes nothing until confirmed', () => {
    render({ images: [image('a'), image('b')], engine: 'podman' });
    expect(text()).toContain('podman image prune: 2 images, up to 2 MB');
    expect(text()).not.toContain('pulled by digest');
    click('cancel');
    expect(ref.close).toHaveBeenCalledWith();
    expect(prune).not.toHaveBeenCalled();
  });

  it('warns that Docker deletes images pulled by digest too', () => {
    render({ images: [image('a'), image('b', 'postgres@sha256:3a42')], engine: 'docker' });
    expect(text()).toContain('1 of them is deleted too');
  });

  it('prunes once, stays open meanwhile, and closes with the result', () => {
    render({ images: [image('a')], engine: 'podman' });
    click('confirm');
    click('confirm');
    click('cancel');
    expect(prune).toHaveBeenCalledTimes(1);
    expect(ref.disableClose).toBe(true);
    expect(ref.close).not.toHaveBeenCalled();
    pending.next({ kind: 'ok', removed: 1, reclaimed: 5 });
    expect(ref.close).toHaveBeenCalledWith({ kind: 'ok', removed: 1, reclaimed: 5 });
  });

  it('explains a refusal and lets the user try again', () => {
    render({ images: [image('a')], engine: 'podman' });
    click('confirm');
    pending.next({ kind: 'busy' });
    fixture.detectChanges();
    expect(el.querySelector('[role=alert]')?.textContent).toContain('working with images');
    click('confirm');
    expect(prune).toHaveBeenCalledTimes(2);
  });
});
