// The administration mode on the page (ADR 0014 S3, TR1b-1): the state and its
// counter, the two requests, and the one rule that an action follows. The
// passwords are visibly fake.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { adminAnswered, adminAsked, closeAdmin, ensureAdmin, openAdmin, withAdmin } from './admin.svelte';
import { adminIsOpen, adminMinutesLeft, adoptAdmin, clearAdmin } from './adminState.svelte';
import { fetchSession, forgetSession } from './session';
import { sentinelCsrf, signedIn } from './session.fixtures';

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
const err = (status: number, code: string, extra: Record<string, unknown> = {}) => json(status, { error: { code, message: 'English server text', recovery: 'x', correlation_id: '0123456789abcdef', ...extra } });
const opened = (s = 900) => json(200, { schema_version: 1, admin: { open: true, remaining_seconds: s } });

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'] });
  vi.setSystemTime(new Date('2026-11-29T10:00:00Z'));
});
afterEach(() => {
  clearAdmin();
  forgetSession();
  adminAnswered(false);
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('the state', () => {
  it('is closed at first, open with the minutes left (rounded up, at least 1), and closes by itself', () => {
    expect(adminIsOpen()).toBe(false);
    expect(adminMinutesLeft()).toBe(0);
    adoptAdmin({ open: true, remaining_seconds: 900 });
    expect(adminIsOpen()).toBe(true);
    expect(adminMinutesLeft()).toBe(15);
    vi.advanceTimersByTime(5 * 60_000 + 1000);
    expect(adminMinutesLeft()).toBe(10);
    vi.advanceTimersByTime(9 * 60_000 + 30_000);
    expect(adminIsOpen()).toBe(true);
    expect(adminMinutesLeft()).toBe(1);
    vi.advanceTimersByTime(30_000);
    expect(adminIsOpen()).toBe(false);
    expect(adminMinutesLeft()).toBe(0);
  });

  it('follows what the service reports; a closed view or no time closes it', () => {
    adoptAdmin({ open: true, remaining_seconds: 120 });
    expect(adminMinutesLeft()).toBe(2);
    adoptAdmin({ open: false, remaining_seconds: 0 });
    expect(adminIsOpen()).toBe(false);
    adoptAdmin({ open: true, remaining_seconds: 0 });
    expect(adminIsOpen()).toBe(false);
    adoptAdmin(undefined);
    expect(adminIsOpen()).toBe(false);
  });

  it('is taken from the session status, and forgotten with the session', async () => {
    await fetchSession(vi.fn(async () => json(200, { ...signedIn, admin: { open: true, remaining_seconds: 600 } })));
    expect(adminMinutesLeft()).toBe(10);
    forgetSession();
    expect(adminIsOpen()).toBe(false);
    // A status without the member, or with a malformed one, is not trusted.
    expect((await fetchSession(vi.fn(async () => json(200, { ...signedIn, admin: { open: 'yes' } })))).ok).toBe(false);
    await fetchSession(vi.fn(async () => json(200, signedIn)));
    expect(adminIsOpen()).toBe(false);
  });
});

describe('the requests', () => {
  it('POST /api/v1/admin sends the password once, as JSON with the CSRF header, and opens the mode', async () => {
    await fetchSession(vi.fn(async () => json(200, signedIn)));
    const f = vi.fn(async () => opened(900));
    expect(await openAdmin('Fake-Pw-For-Tests-1', f as typeof fetch)).toEqual({ ok: true });
    const [url, init] = f.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe('/api/v1/admin');
    expect(init.method).toBe('POST');
    expect(JSON.parse(init.body as string)).toEqual({ password: 'Fake-Pw-For-Tests-1' });
    expect((init.headers as Record<string, string>)['X-Oarfish-CSRF']).toBe(sentinelCsrf);
    expect(adminMinutesLeft()).toBe(15);
    expect(JSON.stringify({ ...localStorage, ...sessionStorage })).not.toContain('Fake-Pw');
  });

  it('keeps the typed code and the wait of a refusal, and does not open the mode', async () => {
    expect(await openAdmin('x', (async () => err(403, 'wrong_password')) as typeof fetch)).toEqual({ ok: false, kind: 'error', code: 'wrong_password', retryAfter: null });
    expect(await openAdmin('x', (async () => err(429, 'rate_limited', { retry_after_seconds: 7 })) as typeof fetch)).toEqual({ ok: false, kind: 'error', code: 'rate_limited', retryAfter: 7 });
    expect(await openAdmin('x', (async () => Promise.reject(new TypeError('offline'))) as typeof fetch)).toEqual({ ok: false, kind: 'network' });
    expect(await openAdmin('x', (async () => err(401, 'unauthenticated')) as typeof fetch)).toEqual({ ok: false, kind: 'session' });
    expect(await openAdmin('x', (async () => json(200, { schema_version: 1 })) as typeof fetch)).toEqual({ ok: false, kind: 'shape' });
    expect(await openAdmin('x', (async () => json(200, { schema_version: 1, admin: { open: true, remaining_seconds: -1 } })) as typeof fetch)).toEqual({ ok: false, kind: 'shape' });
    expect(adminIsOpen()).toBe(false);
  });

  it('DELETE /api/v1/admin ends the mode, and the page shows it closed whatever the answer', async () => {
    adoptAdmin({ open: true, remaining_seconds: 900 });
    const f = vi.fn(async () => err(503, 'unavailable'));
    await closeAdmin(f as typeof fetch);
    expect((f.mock.calls[0] as unknown as [string, RequestInit])[1].method).toBe('DELETE');
    expect(adminIsOpen()).toBe(false);
  });
});

describe('the rule of an action', () => {
  it('open: the action runs at once, once, and no dialog is asked for', async () => {
    adoptAdmin({ open: true, remaining_seconds: 900 });
    const run = vi.fn(async () => 'done');
    expect(await withAdmin(run, () => false)).toBe('done');
    expect(run).toHaveBeenCalledTimes(1);
    expect(adminAsked()).toBe(false);
  });

  it('closed: the dialog is asked for once, and the action goes on when the mode is open', async () => {
    const run = vi.fn(async () => 'done');
    const p = withAdmin(run, () => false);
    await Promise.resolve();
    expect(adminAsked()).toBe(true);
    expect(run).not.toHaveBeenCalled();
    adoptAdmin({ open: true, remaining_seconds: 900 });
    adminAnswered(true);
    expect(await p).toBe('done');
    expect(run).toHaveBeenCalledTimes(1);
    expect(adminAsked()).toBe(false);
  });

  it('closed and cancelled: nothing is sent and the answer is null', async () => {
    const run = vi.fn(async () => 'done');
    const p = withAdmin(run, () => false);
    adminAnswered(false);
    expect(await p).toBeNull();
    expect(run).not.toHaveBeenCalled();
  });

  it('the service says the mode ended on the way: the dialog opens again and the action is sent once more', async () => {
    adoptAdmin({ open: true, remaining_seconds: 900 });
    const run = vi.fn<() => Promise<string>>().mockResolvedValueOnce('admin_required').mockResolvedValueOnce('done');
    const p = withAdmin(run, (r) => r === 'admin_required');
    await vi.advanceTimersByTimeAsync(0);
    expect(adminAsked()).toBe(true);
    expect(adminIsOpen()).toBe(false);
    adoptAdmin({ open: true, remaining_seconds: 900 });
    adminAnswered(true);
    expect(await p).toBe('done');
    expect(run).toHaveBeenCalledTimes(2);
  });

  it('a second refusal is the answer; the dialog is not asked for a third time', async () => {
    adoptAdmin({ open: true, remaining_seconds: 900 });
    const run = vi.fn(async () => 'admin_required');
    const p = withAdmin(run, (r) => r === 'admin_required');
    await vi.advanceTimersByTimeAsync(0);
    adoptAdmin({ open: true, remaining_seconds: 900 });
    adminAnswered(true);
    expect(await p).toBe('admin_required');
    expect(run).toHaveBeenCalledTimes(2);
    expect(adminAsked()).toBe(false);
  });

  it('two actions that wait for the mode are answered by the one dialog', async () => {
    const a = ensureAdmin();
    const b = ensureAdmin();
    adminAnswered(true);
    expect(await Promise.all([a, b])).toEqual([true, true]);
  });
});
