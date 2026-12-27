// The provider contract network.connectivity in the frontend (contract 11.1):
// the address of a plugin's tab, the address in front, and wrong answers.
import { describe, expect, it, vi } from 'vitest';
import { parseSectionHash, remoteAddress, sectionHref, fetchConnectivity } from './connectivity';

describe('connectivity helpers', () => {
  it('parses only #/network/<plugin id>', () => {
    expect(parseSectionHash(sectionHref('tailscale'))).toBe('tailscale');
    for (const bad of ['#/network', '#/network/', '#/network/Tailscale', '#/network/a', '#/network/tailscale/x', '#/x/tailscale/network']) expect(parseSectionHash(bad), bad).toBeNull();
  });

  it('prefers an IPv4 address and has none without addresses', () => {
    const p = { id: 'x', read: 'ok' as const, addresses: ['fd7a:115c:a1e0::7', '100.64.0.7'], stale: false };
    expect(remoteAddress(p)).toBe('100.64.0.7');
    expect(remoteAddress({ ...p, addresses: ['fd7a:115c:a1e0::7'] })).toBe('fd7a:115c:a1e0::7');
    expect(remoteAddress({ ...p, addresses: [] })).toBeNull();
  });

  it('refuses a wrong shape, an error status and a network failure', async () => {
    const answer = (body: unknown, status = 200) => vi.fn().mockResolvedValue(new Response(JSON.stringify(body), { status }));
    const ok = { schema_version: 1, providers: [{ id: 'tailscale', read: 'ok', state: 'connected', addresses: ['100.64.0.7'], stale: false }] };
    expect(await fetchConnectivity(answer(ok))).toHaveLength(1);
    for (const bad of [
      { schema_version: 2, providers: [] },
      { schema_version: 1 },
      { schema_version: 1, providers: [{ ...ok.providers[0], read: 'maybe' }] },
      { schema_version: 1, providers: [{ ...ok.providers[0], addresses: ['a', 'b', 'c', 'd', 'e'] }] },
      { schema_version: 1, providers: [{ ...ok.providers[0], addresses: [1] }] },
      { schema_version: 1, providers: [{ ...ok.providers[0], network: 5 }] },
    ]) {
      expect(await fetchConnectivity(answer(bad)), JSON.stringify(bad)).toBeNull();
    }
    expect(await fetchConnectivity(answer({ error: { code: 'plugins_unavailable' } }, 503))).toBeNull();
    expect(await fetchConnectivity(vi.fn().mockRejectedValue(new TypeError('offline')))).toBeNull();
  });
});
