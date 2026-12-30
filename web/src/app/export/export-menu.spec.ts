import { Clipboard } from '@angular/cdk/clipboard';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Observable, Subject, of } from 'rxjs';

import { detail, finding } from '../core/scans/scans.fixtures';
import { NO_FILTER } from '../scans/findings-filter';
import { ExportMenu, FEEDBACK_MS } from './export-menu';
import { Report } from './report';
import { reportHtml } from './report-html';
import { reportMarkdown } from './report-markdown';
import { scanReport } from './scan-report';

const REPORT = scanReport(detail(), [finding()], 1, NO_FILTER);

describe('ExportMenu', () => {
  let fixture: ComponentFixture<ExportMenu>;
  let el: HTMLElement;
  let copied: string[];
  let copyWorks: boolean;
  let saved: { name: string; file: Blob }[];
  const { createObjectURL, revokeObjectURL } = URL;

  beforeEach(() => {
    copied = [];
    copyWorks = true;
    saved = [];
    let file: Blob;
    // jsdom has neither object URLs nor downloads.
    URL.createObjectURL = (b) => {
      file = b as Blob;
      return 'blob:x';
    };
    URL.revokeObjectURL = () => undefined;
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      saved.push({ name: this.download, file });
    });
    TestBed.configureTestingModule({
      providers: [
        {
          provide: Clipboard,
          useValue: {
            copy: (t: string) => {
              copied.push(t);
              return copyWorks;
            },
          },
        },
      ],
    });
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    Object.assign(URL, { createObjectURL, revokeObjectURL });
  });

  function render(load: () => Observable<Report | null>, disabled = false) {
    fixture = TestBed.createComponent(ExportMenu);
    fixture.componentRef.setInput('note', '1 CVE');
    fixture.componentRef.setInput('load', load);
    fixture.componentRef.setInput('disabled', disabled);
    fixture.detectChanges();
    el = fixture.nativeElement as HTMLElement;
  }

  const text = (n: Element | null | undefined) => n?.textContent?.replace(/\s+/g, ' ').trim();
  const trigger = () => el.querySelector<HTMLButtonElement>('button')!;
  const label = () => text(trigger().querySelector('.label:not(.off)'));
  const status = () => text(el.querySelector('[role=status]'));
  const note = () => text(document.querySelector('.mat-mdc-menu-panel .note'));
  const items = () => [
    ...document.querySelectorAll<HTMLButtonElement>('.mat-mdc-menu-panel [role=menuitem]'),
  ];
  function open() {
    trigger().click();
    fixture.detectChanges();
  }
  function choose(i: number) {
    items()[i].click();
    fixture.detectChanges();
  }

  it('offers the three exports and says what they contain', () => {
    render(() => of(REPORT));
    expect(label()).toBe('Export');
    open();
    expect(note()).toBe('1 CVE');
    expect(items().map(text)).toEqual([
      'Copy as Markdown',
      'Download Markdown (.md)',
      'Download HTML (.html)',
    ]);
    expect(items().every((i) => !i.disabled)).toBe(true);
    const panel = document.querySelector('.mat-mdc-menu-panel')!;
    expect(document.getElementById(panel.getAttribute('aria-describedby')!)).toBe(
      panel.querySelector('.note'),
    );
  });

  it('copies the Markdown and says so for a moment', () => {
    vi.useFakeTimers();
    render(() => of(REPORT));
    open();
    choose(0);
    expect(copied).toEqual([reportMarkdown(REPORT)]);
    expect(label()).toBe('Copied');
    expect(status()).toBe('Copied as Markdown');
    vi.advanceTimersByTime(FEEDBACK_MS);
    fixture.detectChanges();
    expect(label()).toBe('Export');
    expect(status()).toBe('');
  });

  it('keeps the message when copying fails, until the menu opens again', () => {
    vi.useFakeTimers();
    copyWorks = false;
    render(() => of(REPORT));
    open();
    choose(0);
    vi.advanceTimersByTime(FEEDBACK_MS * 2);
    fixture.detectChanges();
    expect(label()).toBe('Export');
    expect(status()).toBe('Couldn’t copy. Download the Markdown file instead.');
    open();
    expect(status()).toBe('');
  });

  it('downloads the same Markdown, and the HTML, under the report’s name', async () => {
    render(() => of(REPORT));
    open();
    choose(1);
    open();
    choose(2);
    expect(saved.map((s) => s.name)).toEqual([`${REPORT.fileName}.md`, `${REPORT.fileName}.html`]);
    expect(saved.map((s) => s.file.type)).toEqual([
      'text/markdown;charset=utf-8',
      'text/html;charset=utf-8',
    ]);
    const read = (b: Blob) =>
      new Promise((done) => {
        const r = new FileReader();
        r.onload = () => done(r.result);
        r.readAsText(b);
      });
    expect(await read(saved[0].file)).toBe(reportMarkdown(REPORT));
    expect(await read(saved[1].file)).toBe(reportHtml(REPORT));
  });

  it('disables the exports while loading and after a failure, and retries on opening', () => {
    const answers: Subject<Report | null>[] = [];
    render(() => {
      answers.push(new Subject());
      return answers.at(-1)!;
    });
    open();
    expect(note()).toBe('Loading CVEs…');
    expect(items().every((i) => i.disabled)).toBe(true);
    answers[0].next(null);
    fixture.detectChanges();
    expect(note()).toBe('Couldn’t load the CVEs. Open the menu again to retry.');
    expect(items().every((i) => i.disabled)).toBe(true);
    fixture.componentInstance.trigger().closeMenu();
    fixture.detectChanges();
    open();
    expect(answers).toHaveLength(2);
    answers[1].next(REPORT);
    fixture.detectChanges();
    expect(note()).toBe('1 CVE');
    expect(items().every((i) => !i.disabled)).toBe(true);
  });

  it('exports nothing when there is nothing to export', () => {
    const load = vi.fn(() => of(REPORT));
    render(load, true);
    open();
    expect(items().every((i) => i.disabled)).toBe(true);
    expect(load).not.toHaveBeenCalled();
  });
});
