import { DELETED_USER_LABEL, displayUsername } from './display-username';

describe('displayUsername', () => {
  it('returns the username when there is one', () => {
    expect(displayUsername('bob')).toBe('bob');
  });

  it('returns "(deleted user)" for null or undefined', () => {
    expect(displayUsername(null)).toBe('(deleted user)');
    expect(displayUsername(undefined)).toBe(DELETED_USER_LABEL);
  });
});
