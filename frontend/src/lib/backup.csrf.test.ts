import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it, vi } from 'vitest';
import { createBackup, inspectBackup, markSaved } from './backup';
import { fetchSession } from './session';

const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });

// The service refuses a change without the protection header, which a stand-in
// server does not notice.
describe('the requests of the backup', () => {
  it('carry the protection token of the sign-in', async () => {
    await fetchSession(vi.fn().mockResolvedValue(json({ schema_version: 1, state: 'authenticated', username: 'u', csrf_token: 'token-1' })));
    const fetch = vi.fn(async () => json({}));
    await createBackup('korrekt-pferd-batterie', ['settings'], fetch);
    await inspectBackup('korrekt-pferd-batterie', 'eA==', fetch);
    await markSaved('ab', fetch);
    expect(fetch).toHaveBeenCalledTimes(3);
    for (const call of fetch.mock.calls as unknown as [string, RequestInit][]) {
      expect((call[1].headers as Record<string, string>)['X-Oarfish-CSRF']).toBe('token-1');
    }
  });

  it('no other client of the page writes without it', () => {
    const dir = join(__dirname);
    const bad = readdirSync(dir)
      .filter((f) => f.endsWith('.ts') && !f.endsWith('.test.ts'))
      .filter((f) => {
        const text = readFileSync(join(dir, f), 'utf8');
        return /method: '(POST|PUT|DELETE)'(?!\s*\|)/.test(text) && !/csrfHeader\(\)|X-Oarfish-CSRF/.test(text);
      });
    expect(bad).toEqual([]);
  });
});
