import { describe, expect, it, vi } from 'vitest';
import { takeSetupToken } from './setupLink';

const fake = 'ab'.repeat(16); // visibly fake

function where(hash: string) {
  const replaceState = vi.fn();
  return { loc: { hash, pathname: '/', search: '' }, hist: { replaceState }, replaceState };
}

describe('takeSetupToken', () => {
  it('takes the token and removes the fragment from the address bar', () => {
    const w = where(`#/setup?token=${fake}`);
    expect(takeSetupToken(w.loc, w.hist)).toBe(fake);
    expect(w.replaceState).toHaveBeenCalledWith(null, '', '/#/');
  });

  it('leaves every other fragment alone', () => {
    for (const hash of ['', '#/', '#/device', '#/setup', `#/setup?token=${fake}x`, '#/setup?token=zz', `#/other?token=${fake}`]) {
      const w = where(hash);
      expect(takeSetupToken(w.loc, w.hist)).toBe('');
      expect(w.replaceState).not.toHaveBeenCalled();
    }
  });
});
