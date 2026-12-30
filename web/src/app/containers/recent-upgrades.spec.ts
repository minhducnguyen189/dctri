import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Subject } from 'rxjs';

import {
  NGINX_LOG,
  UPGRADE_ID,
  rollbackFailed,
  rolledBack,
  upgrade,
  upgraded,
  withLog,
} from '../core/upgrades/upgrades.fixtures';
import { GetUpgradeResult, Upgrade } from '../core/upgrades/upgrades.model';
import { UpgradesService } from '../core/upgrades/upgrades.service';
import { typeSearch } from '../shared/table-search/testing';
import { RecentUpgrades } from './recent-upgrades';

describe('RecentUpgrades', () => {
  let fixture: ComponentFixture<RecentUpgrades>;
  let el: HTMLElement;
  let get: ReturnType<typeof vi.fn>;
  let answers: Subject<GetUpgradeResult>;

  async function show(upgrades: Upgrade[], failed = false) {
    get = vi.fn(() => (answers = new Subject()));
    await TestBed.configureTestingModule({
      imports: [RecentUpgrades],
      providers: [{ provide: UpgradesService, useValue: { get } }],
    }).compileComponents();
    fixture = TestBed.createComponent(RecentUpgrades);
    fixture.componentRef.setInput('upgrades', upgrades);
    fixture.componentRef.setInput('failed', failed);
    el = fixture.nativeElement as HTMLElement;
    await fixture.whenStable();
  }
  const clean = (e: Element | null) => e?.textContent?.replace(/\s+/g, ' ').trim();
  const text = (sel: string) => clean(el.querySelector(sel));
  async function toggle(open: boolean) {
    const d = el.querySelector('details')!;
    d.open = open;
    d.dispatchEvent(new Event('toggle'));
    await fixture.whenStable();
  }

  it('shows nothing until there is an upgrade', async () => {
    await show([]);
    expect(el.textContent?.trim()).toBe('');
  });

  it('shows the change, the result and who started it, also a deleted user (AC 7)', async () => {
    await show([
      upgrade(),
      upgraded({
        id: 'u2',
        containerName: 'db',
        oldImage: 'postgres:16.0',
        newImage: 'postgres:16.1',
        triggeredBy: null,
      }),
    ]);
    const rows = Array.from(el.querySelectorAll('tbody tr')).map((tr) =>
      Array.from(tr.querySelectorAll('td')).slice(0, 4).map(clean),
    );
    expect(text('h2')).toBe('Recent upgrades');
    expect(rows).toEqual([
      ['web', 'nginx:1.25.3 → nginx:1.27.3', 'upgrading', 'alice'],
      ['db', 'postgres:16.0 → postgres:16.1', 'upgraded', '(deleted user)'],
    ]);
    expect(text('time')).toMatch(/^2026-12-2\d \d\d:02$/);
    expect(el.querySelector('details')).toBeNull();
  });

  it('loads the log when "Why it failed" is first opened (AC 3)', async () => {
    await show([rolledBack()]);
    expect(text('summary')).toBe('Why it failed');
    expect(text('details p')).toBe('The new container exited with code 1.');
    expect(get).not.toHaveBeenCalled();
    await toggle(true);
    expect(get).toHaveBeenCalledWith(UPGRADE_ID);
    expect(text('[role=status]')).toBe('Loading the log…');
    answers.next({ kind: 'ok', upgrade: withLog(rolledBack()) });
    await fixture.whenStable();
    expect(el.querySelector('pre.log')?.textContent).toBe(NGINX_LOG);
    await toggle(false);
    await toggle(true);
    expect(get).toHaveBeenCalledTimes(1);
  });

  it('can load the log again after an error', async () => {
    await show([rollbackFailed()]);
    expect(text('details p')).toBe(
      'The new container exited with code 1. web couldn’t be restored.',
    );
    await toggle(true);
    answers.next({ kind: 'failed' });
    await fixture.whenStable();
    expect(text('[role=status]')).toBe('Couldn’t load the log. Close and open this to try again.');
    await toggle(false);
    await toggle(true);
    expect(get).toHaveBeenCalledTimes(2);
  });

  it('does not ask for a log there isn’t', async () => {
    await show([rolledBack({ hasLog: false })]);
    await toggle(true);
    expect(get).not.toHaveBeenCalled();
  });

  it('offers to try again when the list couldn’t be loaded', async () => {
    await show([], true);
    const retry = vi.fn();
    fixture.componentInstance.retry.subscribe(retry);
    expect(text('.error')).toBe('Couldn’t load recent upgrades. Try again');
    el.querySelector<HTMLButtonElement>('button.retry')!.click();
    expect(retry).toHaveBeenCalledTimes(1);
  });

  it('searches container, images, result and user', async () => {
    await show([
      upgrade(),
      upgraded({
        id: 'u2',
        containerName: 'db',
        oldImage: 'postgres:16.0',
        newImage: 'postgres:16.1',
        triggeredBy: 'bob',
      }),
    ]);
    for (const q of ['DB', '16.0', 'postgres:16.1', 'upgraded', 'bob']) {
      typeSearch(el, q);
      await fixture.whenStable();
      expect([...el.querySelectorAll('td.name')].map((td) => td.textContent)).toEqual(['db']);
    }
    expect(text('.count')).toBe('1 of 2 upgrades');
  });
});
