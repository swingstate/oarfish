import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { hostnameTyped, hostnameValid, localUrl, openedUnderAnotherName } from './hostname';

const vector = JSON.parse(
  readFileSync(join(import.meta.dirname, '..', '..', '..', 'backend', 'internal', 'hostname', 'testdata', 'names.json'), 'utf8'),
) as { valid: string[]; invalid: string[] };

describe('the rule of a device name', () => {
  it('follows the shared vector of the service and the root side', () => {
    expect(vector.valid.length).toBeGreaterThanOrEqual(5);
    expect(vector.invalid.length).toBeGreaterThanOrEqual(20);
    for (const name of vector.valid) expect(hostnameValid(name), name).toBe(true);
    for (const name of vector.invalid) expect(hostnameValid(name), JSON.stringify(name)).toBe(false);
  });

  it('sends what was typed in lower case and without spaces around it', () => {
    expect(hostnameTyped('  Oarfish-Test \n')).toBe('oarfish-test');
    expect(hostnameValid(hostnameTyped('Oarfish-Test'))).toBe(true);
    // Nothing else is repaired: a space inside stays and is refused.
    expect(hostnameValid(hostnameTyped('oar fish'))).toBe(false);
  });

  it('writes the address of a name', () => {
    expect(localUrl('oarfish-test')).toBe('https://oarfish-test.local:8484');
  });

  it('knows a page opened under another name; an address always works', () => {
    expect(openedUnderAnotherName('oarfish-test-a', 'oarfish-test.local')).toBe(true);
    expect(openedUnderAnotherName('oarfish-test-a', 'Oarfish-Test-A.local')).toBe(false);
    for (const host of ['192.0.2.7', '127.0.0.1', '[fd00::7]', 'localhost']) expect(openedUnderAnotherName('oarfish-test-a', host), host).toBe(false);
  });
});
