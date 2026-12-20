// The sub-page of a plugin's section on the page Netzwerk (D-C132): the
// address, the section without a card of its own and the core's controls
// beside it, the back link, and the states before and without the plugin.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen } from '@testing-library/svelte';
import NetworkSection from './NetworkSection.svelte';
import { parseSectionHash, remoteAddress, sectionHref, fetchConnectivity } from '../lib/connectivity';
import { de } from '../lib/i18n';
import { forgetPlugins, loadPlugins } from '../lib/plugins.svelte';

afterEach(() => {
  cleanup();
  forgetPlugins();
  vi.unstubAllGlobals();
});

const plugin = {
  id: 'tailscale',
  name_key: 'plg.tailscale.name',
  state: 'active',
  failures: 0,
  contributions: [{ point: 'section', page: 'network', view: 'network' }],
  texts: { de: { 'plg.tailscale.name': 'Tailscale', 'plg.tailscale.x': 'Verbunden' }, en: { 'plg.tailscale.name': 'Tailscale', 'plg.tailscale.x': 'Connected' } },
};

function stub(plugins: unknown[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn().mockImplementation(async (url: string) => {
      if (String(url).startsWith('/api/v1/plugins/view')) {
        return new Response(JSON.stringify({ schema_version: 1, read_at: '2026-12-20T10:00:00Z', stale: false, elements: [{ type: 'text', text_key: 'plg.tailscale.x' }] }));
      }
      return new Response(JSON.stringify({ schema_version: 1, system: 'ok', any_available: true, plugins }));
    }),
  );
}

describe('network section sub-page', () => {
  it('shows the plugin name as h1, the back link and the section', async () => {
    stub([plugin]);
    await loadPlugins();
    render(NetworkSection, { id: 'tailscale' });
    expect(screen.getByRole('heading', { level: 1, name: 'Tailscale' })).toBeTruthy();
    expect(screen.getByTestId('net-back').getAttribute('href')).toBe('#/network');
    expect(screen.getByTestId('net-back').textContent).toContain(de.netBack);
    expect(await screen.findByText('Verbunden')).toBeTruthy();
    expect(screen.getByTestId('plg-frame-tailscale-section')).toBeTruthy();
  });

  it('a plugin without a section here, or not active: says so; before the list: loading', async () => {
    render(NetworkSection, { id: 'tailscale' });
    expect(screen.getByRole('status').textContent).toContain(de.netPageLoading);
    cleanup();
    stub([{ ...plugin, state: 'installed', contributions: [] }]);
    await loadPlugins();
    render(NetworkSection, { id: 'tailscale' });
    expect(screen.getByTestId('net-section-gone').textContent).toContain(de.netSectionGone);
  });
});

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
