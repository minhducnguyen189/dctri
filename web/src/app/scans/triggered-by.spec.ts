import { DELETED_USER_LABEL } from '../shared/display-username';
import { triggeredByLabel } from './triggered-by';

describe('triggeredByLabel', () => {
  it('shows the user who clicked Scan', () => {
    expect(triggeredByLabel({ trigger: 'user', triggeredBy: 'alice', scheduleName: null })).toBe(
      'alice',
    );
  });

  it('shows (deleted user) once that user is gone (AC 6)', () => {
    expect(triggeredByLabel({ trigger: 'user', triggeredBy: null, scheduleName: null })).toBe(
      DELETED_USER_LABEL,
    );
  });

  it('shows schedule: <name> for a schedule, and never (deleted user) (AC 6)', () => {
    expect(
      triggeredByLabel({ trigger: 'schedule', triggeredBy: null, scheduleName: 'nightly' }),
    ).toBe('schedule: nightly');
    expect(triggeredByLabel({ trigger: 'schedule', triggeredBy: null, scheduleName: null })).toBe(
      'schedule',
    );
  });

  it('shows upgrade: <user> for an upgrade scan', () => {
    expect(triggeredByLabel({ trigger: 'upgrade', triggeredBy: 'bob', scheduleName: null })).toBe(
      'upgrade: bob',
    );
    expect(triggeredByLabel({ trigger: 'upgrade', triggeredBy: null, scheduleName: null })).toBe(
      `upgrade: ${DELETED_USER_LABEL}`,
    );
  });

  it('shows candidate: <user> for an evaluation scan (story 017)', () => {
    expect(triggeredByLabel({ trigger: 'candidate', triggeredBy: 'bob', scheduleName: null })).toBe(
      'candidate: bob',
    );
  });

  it('shows pull: <user> for a scan after pull (story 020)', () => {
    expect(triggeredByLabel({ trigger: 'pull', triggeredBy: 'bob', scheduleName: null })).toBe(
      'pull: bob',
    );
    expect(triggeredByLabel({ trigger: 'pull', triggeredBy: null, scheduleName: null })).toBe(
      `pull: ${DELETED_USER_LABEL}`,
    );
  });
});
