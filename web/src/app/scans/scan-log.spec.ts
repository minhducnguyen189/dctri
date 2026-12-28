import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Subject } from 'rxjs';

import { SCAN_POLL_MS, ScanLogResult } from '../core/scans/scans.model';
import { ScansService } from '../core/scans/scans.service';
import { ScanLog } from './scan-log';

describe('ScanLog', () => {
  let f: ComponentFixture<ScanLog>;
  let el: HTMLElement;
  let responses: Subject<ScanLogResult>[];
  let log: ReturnType<typeof vi.fn>;

  function create(live: boolean) {
    responses = [];
    log = vi.fn(() => {
      const s = new Subject<ScanLogResult>();
      responses.push(s);
      return s;
    });
    TestBed.configureTestingModule({
      providers: [{ provide: ScansService, useValue: { log } }],
    });
    f = TestBed.createComponent(ScanLog);
    f.componentRef.setInput('scanId', 'x1');
    f.componentRef.setInput('live', live);
    f.detectChanges();
    el = f.nativeElement as HTMLElement;
  }

  function answer(r: ScanLogResult) {
    const s = responses.at(-1)!;
    s.next(r);
    s.complete();
    f.detectChanges();
    TestBed.tick();
  }
  const text = (sel: string) => el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim();

  afterEach(() => vi.useRealTimers());

  it('shows a finished scan’s log once, without polling', () => {
    vi.useFakeTimers();
    create(false);
    expect(log).toHaveBeenCalledWith('x1');
    expect(text('.muted')).toBe('Loading log…');
    answer({ kind: 'ok', log: 'line 1\nline 2\n' });
    expect(el.querySelector('pre')?.textContent).toBe('line 1\nline 2\n');
    vi.advanceTimersByTime(SCAN_POLL_MS * 3);
    expect(log).toHaveBeenCalledTimes(1);
  });

  it('polls while live, and loads the end once the scan finishes', () => {
    vi.useFakeTimers();
    create(true);
    answer({ kind: 'ok', log: '' });
    expect(text('.muted')).toBe('Waiting for output…');
    vi.advanceTimersByTime(SCAN_POLL_MS);
    expect(log).toHaveBeenCalledTimes(2);
    answer({ kind: 'ok', log: 'a\n' });
    vi.advanceTimersByTime(SCAN_POLL_MS);
    answer({ kind: 'failed', reason: 'server' }); // a failed poll keeps the text
    expect(el.querySelector('pre')?.textContent).toBe('a\n');

    f.componentRef.setInput('live', false);
    f.detectChanges();
    expect(log).toHaveBeenCalledTimes(4);
    answer({ kind: 'ok', log: 'a\nend\n' });
    expect(el.querySelector('pre')?.textContent).toBe('a\nend\n');
    vi.advanceTimersByTime(SCAN_POLL_MS * 3);
    expect(log).toHaveBeenCalledTimes(4);
  });

  it('follows the newest line unless scrolled up', () => {
    vi.useFakeTimers();
    create(true);
    answer({ kind: 'ok', log: 'a\n' });
    const pre = el.querySelector('pre')!;
    let height = 500;
    Object.defineProperty(pre, 'scrollHeight', { get: () => height });
    Object.defineProperty(pre, 'clientHeight', { get: () => 100 });
    pre.scrollTop = 400; // at the end
    pre.dispatchEvent(new Event('scroll'));
    height = 900;
    vi.advanceTimersByTime(SCAN_POLL_MS);
    answer({ kind: 'ok', log: 'a\nb\n' });
    expect(pre.scrollTop).toBe(900);

    pre.scrollTop = 50;
    pre.dispatchEvent(new Event('scroll'));
    vi.advanceTimersByTime(SCAN_POLL_MS);
    answer({ kind: 'ok', log: 'a\nb\nc\n' });
    expect(pre.scrollTop).toBe(50);
  });

  it('says when no log was saved', () => {
    create(false);
    answer({ kind: 'ok', log: '' });
    expect(text('.muted')).toBe('No log was saved for this scan.');
  });

  it('shows an error with Try again', () => {
    create(false);
    answer({ kind: 'failed', reason: 'unreachable' });
    expect(text('[role=alert]')).toContain('Couldn’t load the log.');
    el.querySelector<HTMLButtonElement>('button.retry')!.click();
    answer({ kind: 'ok', log: 'ok\n' });
    expect(el.querySelector('pre')?.textContent).toBe('ok\n');
  });
});
