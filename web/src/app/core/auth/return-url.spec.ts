import { safeReturnUrl } from './return-url';

describe('safeReturnUrl', () => {
  it('keeps same-app paths', () => {
    expect(safeReturnUrl('/images?q=nginx')).toBe('/images?q=nginx');
    expect(safeReturnUrl('/status')).toBe('/status');
  });

  it.each([
    null,
    undefined,
    '',
    'images',
    '//evil.example',
    '/\\evil.example',
    'https://evil.example',
    '/login',
    '/login?x=1',
    '/setup',
  ])('falls back to /images for %s', (raw) => {
    expect(safeReturnUrl(raw)).toBe('/images');
  });
});
