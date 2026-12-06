/**
 * Account form messages, shared with the server (internal/auth/validate.go).
 * The server sends the same text in 400/409 field errors.
 */
export const ACCOUNT_MESSAGES = {
  usernameRequired: 'Enter a username',
  usernameInvalid: 'Use 3–32 letters, numbers, dots, dashes or underscores',
  usernameTaken: 'Username already taken',
  passwordRequired: 'Enter a password',
  passwordTooShort: 'Password must be at least 12 characters',
  passwordTooLong: 'Password must be at most 256 characters',
  confirmRequired: 'Confirm the password',
  confirmMismatch: 'Passwords do not match',
  currentRequired: 'Enter your current password',
  currentWrong: 'Current password is incorrect',
  sameAsCurrent: 'Choose a password different from the current one',
} as const;
