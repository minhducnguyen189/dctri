import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { Subject } from 'rxjs';

import { RemoveImageResult } from '../core/images/images.model';
import { ImagesService } from '../core/images/images.service';
import { DeleteUnusedDialog } from './delete-unused-dialog';
import { UnusedImage } from './unused-images';

const image = (id: string, ...names: string[]): UnusedImage => ({
  id,
  shortId: id,
  names,
  tagged: names.length > 0,
  size: 1_000_000,
});

describe('DeleteUnusedDialog', () => {
  let ref: { close: ReturnType<typeof vi.fn>; disableClose: boolean };
  let calls: { id: string; answer: Subject<RemoveImageResult> }[];
  let fixture: ComponentFixture<DeleteUnusedDialog>;
  let el: HTMLElement;

  function render(...images: UnusedImage[]) {
    ref = { close: vi.fn(), disableClose: false };
    calls = [];
    const remove = vi.fn((id: string) => {
      const answer = new Subject<RemoveImageResult>();
      calls.push({ id, answer });
      return answer;
    });
    TestBed.configureTestingModule({
      imports: [DeleteUnusedDialog],
      providers: [
        { provide: MatDialogRef, useValue: ref },
        { provide: MAT_DIALOG_DATA, useValue: { images } },
        { provide: ImagesService, useValue: { remove } },
      ],
    });
    fixture = TestBed.createComponent(DeleteUnusedDialog);
    el = fixture.nativeElement as HTMLElement;
    fixture.detectChanges();
  }
  const click = (cls: string) => {
    el.querySelector<HTMLButtonElement>(`button.${cls}`)!.click();
    fixture.detectChanges();
  };
  const answer = (r: RemoveImageResult) => {
    calls.at(-1)!.answer.next(r);
    fixture.detectChanges();
  };
  const text = () => el.textContent!.replace(/\s+/g, ' ');

  it('chooses only untagged images until named ones are asked for', () => {
    render(image('a'), image('b', 'mongo:8.0'), image('c', 'postgres@sha256:3a42'));
    expect(text()).toContain('Untagged a');
    expect(text()).not.toContain('mongo:8.0');
    expect(text()).toContain('Delete 1 image');
    expect(text()).toContain('have a name (2)');
    el.querySelector<HTMLInputElement>('.named input')!.click();
    fixture.detectChanges();
    expect(text()).toContain('mongo:8.0');
    expect(text()).toContain('Delete 3 images');
    expect(text()).toContain('up to 3 MB');
  });

  it('can’t confirm with nothing chosen', () => {
    render(image('b', 'mongo:8.0'));
    expect(el.querySelector<HTMLButtonElement>('button.confirm')!.disabled).toBe(true);
    click('cancel');
    expect(ref.close).toHaveBeenCalledWith(undefined);
  });

  it('deletes one at a time, carries on past refusals and reports them', () => {
    render(image('a'), image('b'), image('c'), image('d'));
    click('confirm');
    expect(calls.map((c) => c.id)).toEqual(['a']);
    expect(ref.disableClose).toBe(true);
    expect(text()).toContain('Deleting 1 of 4…');
    answer({ kind: 'ok' });
    answer({ kind: 'in-use' });
    answer({ kind: 'runtime-error', message: 'has child images' });
    answer({ kind: 'not-found' });
    expect(calls.map((c) => c.id)).toEqual(['a', 'b', 'c', 'd']);
    expect(text()).toContain('Deleted 2 images. Skipped 2.');
    expect(text()).toContain('Untagged b: a container uses it now');
    expect(text()).toContain('Untagged c: has child images');
    click('done');
    expect(ref.close).toHaveBeenCalledWith('changed');
  });

  it('Stop ends after the current image', () => {
    render(image('a'), image('b'), image('c'));
    click('confirm');
    click('stop');
    expect(text()).toContain('Stopping after this image…');
    answer({ kind: 'ok' });
    expect(calls).toHaveLength(1);
    expect(text()).toContain('Deleted 1 image. 2 not deleted.');
  });

  it('stops when the page goes away', () => {
    render(image('a'), image('b'));
    click('confirm');
    fixture.destroy();
    calls[0].answer.next({ kind: 'ok' });
    expect(calls).toHaveLength(1);
  });

  it('stops when the server or runtime is lost', () => {
    render(image('a'), image('b'));
    click('confirm');
    answer({ kind: 'runtime-down' });
    expect(calls).toHaveLength(1);
    expect(el.querySelector('[role=alert]')?.textContent).toContain('isn’t reachable');
    expect(text()).toContain('2 not deleted.');
  });
});
