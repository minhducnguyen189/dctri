/** Where to go after signing in when there's no (safe) returnUrl. */
export const DEFAULT_AFTER_LOGIN = '/images';

/**
 * Accept only same-app paths ("/images?q=1"). Anything that could leave the
 * app ("//evil", "/\evil", "https://…") or loop back to sign-in falls back.
 */
export function safeReturnUrl(raw: string | null | undefined): string {
  if (!raw || !raw.startsWith('/') || raw.startsWith('//') || raw.startsWith('/\\'))
    return DEFAULT_AFTER_LOGIN;
  const path = raw.split(/[?#]/, 1)[0];
  if (path === '/login' || path === '/setup' || path === '/change-password') return DEFAULT_AFTER_LOGIN;
  return raw;
}
