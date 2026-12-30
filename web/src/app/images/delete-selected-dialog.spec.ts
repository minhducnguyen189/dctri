import { TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { of } from 'rxjs';

import { ImagesService } from '../core/images/images.service';
import { DeleteSelectedDialog } from './delete-selected-dialog';
import { UnusedImage } from './unused-images';

const image = (id: string, ...names: string[]): UnusedImage => ({
  id,
  shortId: id,
  names,
  tagged: names.length > 0,
  size: 1_000_000,
});

describe('DeleteSelectedDialog', () => {
  const remove = vi.fn(() => of({ kind: 'ok' }));

  function render(images: UnusedImage[], inUse: UnusedImage[]) {
    remove.mockClear();
    TestBed.configureTestingModule({
      imports: [DeleteSelectedDialog],
      providers: [
        { provide: MatDialogRef, useValue: { close: vi.fn() } },
        { provide: MAT_DIALOG_DATA, useValue: { images, inUse } },
        { provide: ImagesService, useValue: { remove } },
      ],
    });
    const fixture = TestBed.createComponent(DeleteSelectedDialog);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    return {
      el,
      text: () => el.textContent!.replace(/\s+/g, ' '),
      confirm: () => el.querySelector<HTMLButtonElement>('button.confirm')!,
      detect: () => fixture.detectChanges(),
    };
  }

  it('names every tag, keeps images in use apart and deletes only the others', () => {
    const d = render([image('a', 'nginx:1', 'nginx:latest'), image('b')], [image('c', 'redis:7')]);
    expect(d.text()).toContain('nginx:1, nginx:latest');
    expect(d.text()).toContain('Untagged b');
    expect(d.el.querySelector('.in-use')?.textContent).toContain('redis:7');
    expect(d.text()).toContain('Delete 2 images');
    d.confirm().click();
    d.detect();
    expect(remove.mock.calls).toEqual([['a'], ['b']]);
    expect(d.text()).toContain('Deleted 2 images.');
  });

  it('can’t confirm when every selected image is in use', () => {
    const d = render([], [image('c', 'redis:7')]);
    expect(d.confirm().disabled).toBe(true);
    expect(d.text()).toContain('Won’t be deleted: used by a container');
  });
});
