import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { Subject } from 'rxjs';

import { ContainerActionResult, ContainerRow } from '../core/containers/containers.model';
import { ContainersService } from '../core/containers/containers.service';
import { RemoveContainerDialog } from './remove-container-dialog';

describe('RemoveContainerDialog', () => {
  let fixture: ComponentFixture<RemoveContainerDialog>;
  let el: HTMLElement;
  let ref: { close: ReturnType<typeof vi.fn>; disableClose: boolean };
  let act: ReturnType<typeof vi.fn>;
  let results: Subject<ContainerActionResult>;
  const ha: ContainerRow = {
    id: 'b'.repeat(64),
    name: 'homeassistant',
    image: 'ghcr.io/home-assistant/home-assistant:2024.1',
    imageId: 'sha256:c',
    imageExists: true,
    state: 'exited',
    status: 'Exited (1) 2 hours ago',
    ports: [],
    composeProject: '',
    created: null,
    self: false,
  };

  beforeEach(async () => {
    ref = { close: vi.fn(), disableClose: false };
    results = new Subject<ContainerActionResult>();
    act = vi.fn(() => results);
    await TestBed.configureTestingModule({
      imports: [RemoveContainerDialog],
      providers: [
        { provide: ContainersService, useValue: { act } },
        { provide: MatDialogRef, useValue: ref },
        { provide: MAT_DIALOG_DATA, useValue: { container: ha } },
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(RemoveContainerDialog);
    el = fixture.nativeElement as HTMLElement;
    await settle();
  });

  async function settle() {
    fixture.detectChanges();
    await fixture.whenStable();
  }

  const text = (sel: string) =>
    el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim() ?? null;
  const input = () => el.querySelector<HTMLInputElement>('input')!;
  const cancel = () => el.querySelector<HTMLButtonElement>('button.cancel')!;
  const confirm = () => el.querySelector<HTMLButtonElement>('button.confirm')!;

  async function type(value: string) {
    input().value = value;
    input().dispatchEvent(new Event('input'));
    await settle();
  }
  async function submit() {
    confirm().click();
    await settle();
  }
  async function answer(r: ContainerActionResult) {
    results.next(r);
    results.complete();
    await settle();
  }

  it('names the container and asks for its name (AC 3)', () => {
    expect(text('h2')).toBe('Remove “homeassistant”?');
    expect(text('p')).toBe('The container is deleted. Named volumes are kept.');
    expect(text('label')).toBe('Type the container name to confirm');
    expect(text('.hint')).toBe('homeassistant');
    expect(input().getAttribute('aria-describedby')).toBe('rc-name-hint');
    expect(text('button.confirm')).toBe('Remove container');
  });

  it('keeps Remove container disabled until the name matches exactly', async () => {
    expect(confirm().getAttribute('aria-disabled')).toBe('true');
    for (const wrong of ['', 'homeassist', 'HomeAssistant', ' homeassistant', 'homeassistant ']) {
      await type(wrong);
      expect(confirm().getAttribute('aria-disabled')).toBe('true');
      await submit();
    }
    expect(act).not.toHaveBeenCalled();
    await type('homeassistant');
    expect(confirm().getAttribute('aria-disabled')).not.toBe('true');
  });

  it('removes on Enter in the field once the name matches', async () => {
    await type('homeassistant');
    el.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }));
    await settle();
    expect(act).toHaveBeenCalledWith(ha.id, 'remove');
  });

  it('while removing: busy label, Cancel and close disabled; then closes with removed', async () => {
    await type('homeassistant');
    await submit();
    expect(text('button.confirm')).toBe('Removing…');
    expect(cancel().getAttribute('aria-disabled')).toBe('true');
    expect(ref.disableClose).toBe(true);
    cancel().click();
    await submit();
    expect(act).toHaveBeenCalledTimes(1);
    expect(ref.close).not.toHaveBeenCalled();
    await answer({ kind: 'ok' });
    expect(ref.disableClose).toBe(false);
    expect(ref.close).toHaveBeenCalledWith('removed');
  });

  it('Cancel before trying closes with undefined', () => {
    cancel().click();
    expect(ref.close).toHaveBeenCalledWith();
  });

  it('closes with gone on 404', async () => {
    await type('homeassistant');
    await submit();
    await answer({ kind: 'not-found' });
    expect(ref.close).toHaveBeenCalledWith('gone');
  });

  it('closes with runtime-down when the runtime is unavailable', async () => {
    await type('homeassistant');
    await submit();
    await answer({ kind: 'runtime-down' });
    expect(ref.close).toHaveBeenCalledWith('runtime-down');
  });

  it('shows the engine’s message, stays open, can retry, and Cancel then closes with failed (AC 4)', async () => {
    await type('homeassistant');
    await submit();
    await answer({
      kind: 'runtime-error',
      message: 'removal of container homeassistant is already in progress',
    });
    expect(text('app-banner')).toBe(
      'Remove “homeassistant” failed: removal of container homeassistant is already in progress',
    );
    expect(el.querySelector('app-banner')?.getAttribute('role')).toBe('alert');
    expect(ref.close).not.toHaveBeenCalled();
    results = new Subject<ContainerActionResult>();
    await submit();
    expect(act).toHaveBeenCalledTimes(2);
    await answer({ kind: 'failed', reason: 'server' });
    expect(text('app-banner')).toContain('docker compose logs dctri');
    cancel().click();
    expect(ref.close).toHaveBeenCalledWith('failed');
  });

  it('asks to stop a container that is running again', async () => {
    await type('homeassistant');
    await submit();
    await answer({ kind: 'running' });
    expect(text('app-banner')).toBe('Stop “homeassistant” before removing it.');
  });

  it('says so when the container is being upgraded', async () => {
    await type('homeassistant');
    await submit();
    await answer({ kind: 'upgrading' });
    expect(text('app-banner')).toBe('“homeassistant” is being upgraded. Wait until it finishes.');
  });

  it('explains an unreachable server', async () => {
    await type('homeassistant');
    await submit();
    await answer({ kind: 'failed', reason: 'unreachable' });
    expect(text('app-banner')).toContain('docker compose ps');
  });
});
