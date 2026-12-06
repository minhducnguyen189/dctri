import { AbstractControl, ValidationErrors, ValidatorFn } from '@angular/forms';

/** Same rule as the server: 3–32 of A–Z a–z 0–9 . _ - after trimming. */
const USERNAME = /^[A-Za-z0-9._-]{3,32}$/;

export const usernameValidator: ValidatorFn = (c: AbstractControl): ValidationErrors | null => {
  const v = String(c.value ?? '').trim();
  if (v === '') return { required: true };
  return USERNAME.test(v) ? null : { username: true };
};

/** Length in Unicode code points, as the server counts runes (not UTF-16 units). */
export function codePointLength(min: number, max: number): ValidatorFn {
  return (c: AbstractControl): ValidationErrors | null => {
    const v = String(c.value ?? '');
    if (v === '') return null; // Validators.required reports empty
    const n = [...v].length;
    if (n < min) return { minCodePoints: { min, actual: n } };
    if (n > max) return { maxCodePoints: { max, actual: n } };
    return null;
  };
}

/** Group validator: sets `passwordsMatch` on the group when both are filled and differ. */
export function passwordsMatch(a: string, b: string): ValidatorFn {
  return (g: AbstractControl): ValidationErrors | null => {
    const x = g.get(a)?.value as string | undefined;
    const y = g.get(b)?.value as string | undefined;
    return x && y && x !== y ? { passwordsMatch: true } : null;
  };
}
