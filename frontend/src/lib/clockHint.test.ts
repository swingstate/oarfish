import { describe, expect, it } from 'vitest';
import { errorText } from './authErrors';
import { loginCode } from './session';

const answer = (date: Date) =>
  (() => Promise.resolve(new Response(JSON.stringify({ error: { code: 'wrong_code' } }), { status: 401, headers: { Date: date.toUTCString() } }))) as typeof fetch;

describe('clock hint of the second factor (ADR 0024 T11)', () => {
  it('names the clock when the hardware is far off', async () => {
    const r = await loginCode('000000', false, answer(new Date(Date.now() - 10 * 60_000)));
    expect(r).toMatchObject({ ok: false, code: 'wrong_code', clockOffMinutes: 10 });
    expect(!r.ok && errorText(r.code, null, r.clockOffMinutes).text).toContain('10');
  });

  it('says nothing about it when the clocks agree', async () => {
    const r = await loginCode('000000', false, answer(new Date()));
    expect(!r.ok && r.clockOffMinutes).toBeUndefined();
  });
});
