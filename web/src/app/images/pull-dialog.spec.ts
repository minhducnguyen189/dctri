import { TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { Router } from '@angular/router';
import { Subject } from 'rxjs';

import { PULLED_IMAGE, pullJob, pulled } from '../core/pulls/pulls.fixtures';
import { GetPullResult, PullJob, StartPullResult } from '../core/pulls/pulls.model';
import { PullService } from '../core/pulls/pull.service';
import { SCAN_POLL_MS } from '../core/scans/scans.model';
import { PullDialog, PullDialogData } from './pull-dialog';

describe('PullDialog', () => {
  let ref: { close: ReturnType<typeof vi.fn> };
  let starts: Subject<StartPullResult>[];
  let gets: Subject<GetPullResult>[];
  let start: ReturnType<typeof vi.fn>;
  let get: ReturnType<typeof vi.fn>;
  let navigate: ReturnType<typeof vi.fn>;

  function render(data: Partial<PullDialogData> = {}) {
    ref = { close: vi.fn() };
    starts = [];
    gets = [];
    start = vi.fn(() => {
      const s = new Subject<StartPullResult>();
      starts.push(s);
      return s;
    });
    get = vi.fn(() => {
      const s = new Subject<GetPullResult>();
      gets.push(s);
      return s;
    });
    navigate = vi.fn(() => Promise.resolve(true));
    TestBed.configureTestingModule({
      imports: [PullDialog],
      providers: [
        { provide: MatDialogRef, useValue: ref },
        {
          provide: MAT_DIALOG_DATA,
          useValue: { ref: 'nginx:1.27.3', registry: 'Docker Hub', ...data },
        },
        { provide: PullService, useValue: { start, get } },
        { provide: Router, useValue: { navigate } },
      ],
    });
    const fixture = TestBed.createComponent(PullDialog);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    const btn = (cls: string) => el.querySelector<HTMLButtonElement>(`.actions button.${cls}`);
    const box = () => el.querySelector<HTMLInputElement>('input[type="checkbox"]')!;
    return { fixture, el, btn, box };
  }

  function started(job: PullJob, fixture: { detectChanges(): void }) {
    starts.at(-1)!.next({ kind: 'ok', job, created: true });
    fixture.detectChanges();
  }

  afterEach(() => vi.useRealTimers());

  it('confirms with the tag, a checked Scan after pull, and the registry', () => {
    const { el, btn, box } = render();
    expect(el.querySelector('h2')?.textContent).toBe('Pull nginx');
    expect(el.querySelector('.ro')?.textContent?.trim()).toBe('1.27.3');
    expect(box().checked).toBe(true);
    expect(el.textContent).toContain('The image is downloaded from Docker Hub.');
    expect(btn('go')?.textContent?.trim()).toBe('Pull');
    expect(btn('cancel')?.textContent?.trim()).toBe('Cancel');
  });

  it('sends the checkbox and shows progress with a locked checkbox (AC 1, AC 2, AC 5)', () => {
    const { fixture, el, btn, box } = render();
    box().click();
    fixture.detectChanges();
    btn('go')!.click();
    fixture.detectChanges();
    expect(start).toHaveBeenCalledWith('nginx:1.27.3', false);
    expect(btn('go')?.textContent?.trim()).toBe('Pulling…');
    started(pullJob({ scanAfter: false }), fixture);
    expect(el.querySelector('.pline')?.textContent?.trim()).toBe(
      'Downloading 4 / 7 layers · 112 / 187 MB',
    );
    expect(el.querySelector('.bar')?.getAttribute('aria-valuenow')).toBe('60');
    expect(box().disabled).toBe(true);
    expect(box().checked).toBe(false);
    expect(el.textContent).toContain('You can close this; the pull continues.');
    expect(btn('close')).not.toBeNull();
    expect(el.querySelector('[role="status"]')?.textContent).toBe('Pulling nginx:1.27.3');
  });

  it('shows an indeterminate bar until sizes are known', () => {
    const { fixture, el, btn } = render();
    btn('go')!.click();
    started(pullJob({ progress: { current: 0, total: 0, layers: 7, layersDone: 2 } }), fixture);
    expect(el.querySelector('.bar.indet')).not.toBeNull();
    expect(el.querySelector('.pline')?.textContent?.trim()).toBe('Downloading 2 / 7 layers');
  });

  it('polls while running and shows the succeeded state with Open image', () => {
    vi.useFakeTimers();
    const { fixture, el, btn } = render();
    btn('go')!.click();
    started(pullJob(), fixture);
    vi.advanceTimersByTime(SCAN_POLL_MS);
    expect(get).toHaveBeenCalledTimes(1);
    gets[0].next({ kind: 'ok', job: pulled() });
    fixture.detectChanges();
    expect(el.querySelector('app-banner')?.textContent).toContain(
      'Pulled nginx:1.27.3 · 187 MB. A scan is queued.',
    );
    vi.advanceTimersByTime(SCAN_POLL_MS * 2);
    expect(get).toHaveBeenCalledTimes(1);
    btn('open')!.click();
    expect(ref.close).toHaveBeenCalledWith(pulled());
    expect(navigate).toHaveBeenCalledWith(['/images', PULLED_IMAGE.slice(7)]);
  });

  it('says no scan was queued when Scan after pull was off', () => {
    const { el } = render({ job: pulled({ scanAfter: false, scanId: null }) });
    expect(el.querySelector('app-banner')?.textContent).toContain('No scan was queued.');
  });

  it('shows Already up to date (AC 4)', () => {
    const { el, btn } = render({ job: pulled({ status: 'up_to_date', scanId: null }) });
    const banner = el.querySelector('app-banner')!;
    expect(banner.classList).toContain('info');
    expect(banner.textContent).toContain('Already up to date');
    expect(banner.textContent).toContain('nginx:1.27.3 on this host matches the registry.');
    expect(btn('open')).not.toBeNull();
  });

  it('shows the registry error under a lead line, without Try again when retrying cannot help (AC 3)', () => {
    const { el, btn } = render({
      job: pullJob({
        status: 'failed',
        error: {
          code: 'not_found',
          message: 'manifest for nginx:1.27.3 not found: manifest unknown',
        },
      }),
    });
    const banner = el.querySelector('app-banner[role="alert"]')!;
    expect(banner.textContent).toContain('This tag doesn’t exist on the registry.');
    expect(banner.querySelector('.msg')?.textContent).toBe(
      'manifest for nginx:1.27.3 not found: manifest unknown',
    );
    expect(btn('retry')).toBeNull();
  });

  it('offers Try again for a rate limit, which starts a new pull', () => {
    const { fixture, btn } = render({
      job: pullJob({
        status: 'failed',
        error: { code: 'rate_limited', message: 'toomanyrequests' },
      }),
    });
    btn('retry')!.click();
    fixture.detectChanges();
    expect(start).toHaveBeenCalledWith('nginx:1.27.3', true);
  });

  it('keeps the confirm controls when the start request fails', () => {
    const { fixture, el, btn } = render();
    btn('go')!.click();
    starts[0].next({ kind: 'failed', reason: 'unreachable' });
    fixture.detectChanges();
    expect(el.querySelector('app-banner[role="alert"]')?.textContent).toContain(
      'Couldn’t start the pull.',
    );
    expect(btn('go')?.textContent?.trim()).toBe('Try again');
    btn('go')!.click();
    expect(start).toHaveBeenCalledTimes(2);
  });

  it('shows the lost state when the job is gone', () => {
    vi.useFakeTimers();
    const { fixture, el, btn } = render({ job: pullJob() });
    vi.advanceTimersByTime(SCAN_POLL_MS);
    gets[0].next({ kind: 'gone' });
    fixture.detectChanges();
    expect(el.textContent).toContain('dctri no longer has this pull’s status');
    expect(btn('retry')?.textContent?.trim()).toBe('Pull again');
    btn('close')!.click();
    expect(ref.close).toHaveBeenCalledWith(pullJob());
  });

  it('Close mid-pull returns the job and Cancel returns nothing', () => {
    const a = render({ job: pullJob() });
    a.btn('close')!.click();
    expect(ref.close).toHaveBeenCalledWith(pullJob());
    TestBed.resetTestingModule();
    const b = render();
    b.btn('cancel')!.click();
    expect(ref.close).toHaveBeenCalledWith(undefined);
  });
});
