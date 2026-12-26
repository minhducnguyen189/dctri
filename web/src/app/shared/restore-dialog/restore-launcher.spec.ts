import { TestBed } from '@angular/core/testing';
import { MatDialog } from '@angular/material/dialog';
import { Router, provideRouter } from '@angular/router';
import { of } from 'rxjs';

import { AuthService } from '../../core/auth/auth.service';
import { SetupService } from '../../core/setup/setup.service';
import { RestoreDialogResult } from './restore-dialog';
import { RestoreLauncher } from './restore-launcher';

describe('RestoreLauncher', () => {
  const signedOut = vi.fn();
  const markDone = vi.fn();
  const open = vi.fn();

  async function run(result: RestoreDialogResult) {
    vi.clearAllMocks();
    open.mockReturnValue({ afterClosed: () => of(result) });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: AuthService, useValue: { signedOut } },
        { provide: SetupService, useValue: { markDone } },
        { provide: MatDialog, useValue: { open } },
      ],
    });
    const navigate = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
    await TestBed.inject(RestoreLauncher).open('setup');
    expect(open.mock.calls[0][1]).toMatchObject({ data: { source: 'setup' }, width: '480px' });
    return navigate;
  }

  it.each([
    ['restored', '/login?reason=restored'],
    ['already-set-up', '/login'],
  ] as const)('%s signs out and goes to %s', async (result, url) => {
    const navigate = await run(result);
    expect(signedOut).toHaveBeenCalledOnce();
    expect(markDone).toHaveBeenCalledOnce();
    expect(navigate).toHaveBeenCalledExactlyOnceWith(url, { replaceUrl: true });
  });

  it('cancelled: nothing changes', async () => {
    const navigate = await run(undefined);
    expect(signedOut).not.toHaveBeenCalled();
    expect(navigate).not.toHaveBeenCalled();
  });
});
