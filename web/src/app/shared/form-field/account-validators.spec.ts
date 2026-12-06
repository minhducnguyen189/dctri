import { FormControl, FormGroup } from '@angular/forms';

import { codePointLength, passwordsMatch, usernameValidator } from './account-validators';

describe('account validators', () => {
  it('usernameValidator mirrors the server rule', () => {
    const v = (s: string) => usernameValidator(new FormControl(s));
    expect(v('admin')).toBeNull();
    expect(v('  admin  ')).toBeNull();
    expect(v('a.b_c-d')).toBeNull();
    expect(v('   ')).toEqual({ required: true });
    expect(v('ab')).toEqual({ username: true });
    expect(v('a'.repeat(33))).toEqual({ username: true });
    expect(v('ad min')).toEqual({ username: true });
  });

  it('codePointLength counts code points, not UTF-16 units', () => {
    const v = codePointLength(12, 256);
    expect(v(new FormControl(''))).toBeNull();
    expect(v(new FormControl('elevenchars'))).toEqual({ minCodePoints: { min: 12, actual: 11 } });
    expect(v(new FormControl('twelve chars'))).toBeNull();
    expect(v(new FormControl('🔒'.repeat(12)))).toBeNull(); // 24 UTF-16 units, 12 code points
    expect(v(new FormControl('🔒'.repeat(11)))).toEqual({ minCodePoints: { min: 12, actual: 11 } });
    expect(v(new FormControl('x'.repeat(257)))).toEqual({ maxCodePoints: { max: 256, actual: 257 } });
  });

  it('passwordsMatch flags only filled, different values', () => {
    const g = (a: string, b: string) =>
      new FormGroup({ p: new FormControl(a), c: new FormControl(b) }, { validators: passwordsMatch('p', 'c') });
    expect(g('twelve chars', 'twelve chars').errors).toBeNull();
    expect(g('twelve chars', '').errors).toBeNull();
    expect(g('twelve chars', 'twelve chars!').errors).toEqual({ passwordsMatch: true });
  });
});
