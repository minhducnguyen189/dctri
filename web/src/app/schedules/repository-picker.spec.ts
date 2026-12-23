import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';

import { IMAGES_URL } from '../core/images/images.model';
import { RepositoryPicker } from './repository-picker';

describe('RepositoryPicker', () => {
  let fixture: ComponentFixture<RepositoryPicker>;
  let http: HttpTestingController;
  let el: HTMLElement;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [RepositoryPicker],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    }).compileComponents();
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  async function settle() {
    fixture.detectChanges();
    await fixture.whenStable();
  }

  async function open(selected: string[]) {
    fixture = TestBed.createComponent(RepositoryPicker);
    fixture.componentRef.setInput('fieldId', 'repos');
    fixture.componentRef.setInput('selected', selected);
    el = fixture.nativeElement as HTMLElement;
    await settle();
  }

  /** Each argument is one image's repositories. */
  async function flush(...images: string[][]) {
    http.expectOne(IMAGES_URL).flush({
      images: images.map((repos, i) => ({
        id: `sha256:${i}`,
        tags: repos.map((repository) => ({ repository, tag: `${i}` })),
        size: 1,
        created: null,
        containers: 0,
      })),
    });
    await settle();
  }

  async function fail(status: number, body: object) {
    http.expectOne(IMAGES_URL).flush(body, { status, statusText: 'x' });
    await settle();
  }

  const text = (sel: string) =>
    el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim() ?? null;
  const rows = () =>
    [...el.querySelectorAll('label.check')].map((l) => [
      l.querySelector<HTMLInputElement>('input')!.checked,
      l.textContent!.replace(/\s+/g, ' ').trim(),
    ]);
  const box = (i: number) => el.querySelectorAll<HTMLInputElement>('label.check input')[i];

  it('lists each repository once, sorted, without untagged images', async () => {
    await open([]);
    expect(text('.sr-only')).toBe('Loading repositories…');
    await flush(['postgres'], ['nginx', 'ghcr.io/org/app'], ['nginx'], []);
    expect(rows()).toEqual([
      [false, 'ghcr.io/org/app'],
      [false, 'nginx'],
      [false, 'postgres'],
    ]);
    expect(text('legend')).toBe('Repositories 0 selected');
  });

  it('keeps a saved repository that left the host, ticked or not', async () => {
    await open(['postgres', 'redis']);
    await flush(['nginx'], ['postgres']);
    expect(rows()).toEqual([
      [false, 'nginx'],
      [true, 'postgres'],
      [true, 'redis not on this host'],
    ]);
    box(2).click();
    await settle();
    expect(fixture.componentInstance.selected()).toEqual(['postgres']);
    expect(rows()[2]).toEqual([false, 'redis not on this host']);
    expect(text('legend')).toBe('Repositories 1 selected');
    box(0).click();
    expect(fixture.componentInstance.selected()).toEqual(['nginx', 'postgres']);
  });

  it('runtime down: warns, and still offers the saved repositories', async () => {
    await open(['postgres', 'redis']);
    await fail(503, { error: 'runtime_unavailable' });
    expect(text('app-banner')).toBe(
      'Container runtime not reachable. Only the repositories already saved are shown.',
    );
    expect(rows()).toEqual([
      [true, 'postgres'],
      [true, 'redis'],
    ]);
  });

  it('load failure: Try again reloads', async () => {
    await open(['postgres']);
    await fail(500, { error: 'internal' });
    expect(text('app-banner')).toContain('Couldn’t load repositories.');
    expect(rows()).toEqual([[true, 'postgres']]);
    el.querySelector<HTMLButtonElement>('button.retry')!.click();
    await settle();
    await flush(['nginx']);
    expect(rows().length).toBe(2);
    expect(el.querySelector('app-banner')).toBeNull();
  });

  it('no tagged images', async () => {
    await open([]);
    await flush([]);
    expect(text('.none')).toBe('No tagged images on this host.');
  });

  it('describes the group with its error, and locks while saving', async () => {
    await open([]);
    await flush(['nginx']);
    fixture.componentRef.setInput('error', 'Select at least one repository');
    fixture.componentRef.setInput('locked', true);
    await settle();
    expect(text('#repos-error')).toBe('Select at least one repository');
    expect(el.querySelector('fieldset')?.getAttribute('aria-describedby')).toBe('repos-error');
    expect(box(0).disabled).toBe(true);
  });
});
