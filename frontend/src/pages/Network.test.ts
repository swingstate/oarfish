// The page Netzwerk (task N1, ORB-NET-001, ORB-NET-002 in part; docs/UI.md,
// "Network page"; compact layout of D-C132): the cards Heimnetz, Fernzugriff
// and Datenverkehr, the interfaces in tabs with IPv6 under "Erweitert", the
// Wi-Fi signal, both languages, the empty and failed states, live updates,
// and no SSID, no hardware address and no note about hidden addresses.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { loadRenderer } from '../components/plugin/Lazy.svelte';
import Network from './Network.svelte';
import { interfaceName } from '../lib/network';
import { FakeEventSource } from '../lib/eventsource.fake';
import { installFakes, metricsWith, snapshotAt, stubMetrics, textOf } from '../lib/harness.fake';
import { de, en, t } from '../lib/i18n';
import { setLang } from '../lib/lang.svelte';
import { behindStubRouting, ethernetOnly, hiddenAddresses, hiddenRouting, piMetrics, wifiNoSignal } from '../lib/metrics.fixtures';
import { signalWord } from '../lib/network';
import { forgetPlugins, loadPlugins } from '../lib/plugins.svelte';
import type { MetricsResponse } from '../lib/metrics';

beforeEach(installFakes);
afterEach(() => {
  cleanup();
  setLang('de');
  forgetPlugins();
  vi.unstubAllGlobals();
});

async function open(body: MetricsResponse = piMetrics): Promise<FakeEventSource> {
  stubMetrics(body);
  render(Network);
  await screen.findByTestId('interfaces');
  FakeEventSource.last.open();
  return FakeEventSource.last;
}

const advanced = () => within(screen.getByTestId('advanced'));

describe('network page', () => {
  it('shows the three upper cards and the interface of the default route, in German', async () => {
    await open();
    expect(screen.getByRole('heading', { level: 1, name: de.networkTitle })).toBeTruthy();
    for (const name of [de.netHome, de.netRemote, de.netTraffic, de.netPageInterfaces]) expect(screen.getByRole('heading', { level: 2, name })).toBeTruthy();
    expect(textOf('home-address')).toBe('192.0.2.15');
    expect(textOf('gateway')).toBe('192.0.2.1');
    expect(textOf('dns-servers')).toBe('192.0.2.53');
    expect(textOf('rx-total')).toBe('117,7 MiB');
    const nic = screen.getByTestId('iface-wlan0');
    expect(within(nic).getByText(de.netState)).toBeTruthy();
    expect(textOf('ipv4-wlan0')).toBe('192.0.2.15/24');
    expect(textOf('signal-wlan0')).toBe('-52 dBm, Linkqualität 58 (gut)');
    expect(textOf('totals-wlan0')).toBe('117,7 MiB / 22,4 MiB');
    // One interface: no tabs.
    expect(screen.queryByRole('tablist')).toBeNull();
  });

  it('shows IPv4 only in front; IPv6 addresses, route and servers are under Erweitert, closed', async () => {
    await open();
    const front = [...document.querySelectorAll('[data-testid=network-page] .top, [data-testid=network-page] .cols')].map((e) => e.textContent).join(' ');
    expect(front).not.toContain('2001:db8');
    expect(front).not.toContain('fe80');
    expect(screen.getByTestId('advanced').hasAttribute('open')).toBe(false);
    expect(advanced().getByText(de.netAdvanced)).toBeTruthy();
    expect(textOf('ipv6-wlan0')).toBe('2001:db8::15/64');
    expect(textOf('route-ipv6')).toBe('fe80::abcd%wlan0 über wlan0');
    expect(textOf('dns-ipv6')).toBe('2001:db8::53');
  });

  it('a device without IPv4 shows its IPv6 address and route in front', async () => {
    await open(
      metricsWith((m) => {
        m.network[0]!.ipv4 = [];
        m.network[0]!.ipv4_cidr = [];
        m.routing!.ipv4 = { status: 'none', interface: null, gateway: null, gateway_hidden: false };
      }),
    );
    expect(textOf('home-address')).toBe('2001:db8::15');
    expect(textOf('gateway')).toBe('fe80::abcd%wlan0');
    expect(textOf('ipv4-wlan0')).toBe(t.netNoAddress);
  });

  it('shows the same in English', async () => {
    setLang('en');
    await open();
    expect(screen.getByRole('heading', { level: 1, name: en.networkTitle })).toBeTruthy();
    expect(textOf('signal-wlan0')).toBe('-52 dBm, link quality 58 (good)');
    expect(screen.getByRole('heading', { level: 2, name: en.netPageInterfaces })).toBeTruthy();
    expect(screen.getByRole('heading', { level: 2, name: en.netHome })).toBeTruthy();
  });

  it('Ethernet only: no signal row, the link speed, IPv4 with prefix', async () => {
    await open(metricsWith((m) => (m.network = structuredClone(ethernetOnly))));
    expect(screen.queryByTestId('signal-eth0')).toBeNull();
    expect(textOf('ipv4-eth0')).toBe('198.51.100.40/24');
    expect(screen.getByText(de.netSpeed)).toBeTruthy();
    expect(textOf('ipv6-eth0')).toBe('2001:db8:0:1::40/64');
  });

  it('several interfaces: one tab each, the one with the default route chosen, the choice kept with new values', async () => {
    const es = await open(metricsWith((m) => (m.network = [...structuredClone(wifiNoSignal), { ...structuredClone(ethernetOnly[0]!), state: 'down' }])));
    const tabs = within(screen.getByRole('tablist', { name: de.netPageInterfaces })).getAllByRole('tab');
    expect(tabs.map((b) => b.textContent?.trim())).toEqual(['WLAN · wlan0', 'WLAN · wlan1', 'Ethernet']);
    expect(tabs[0]!.getAttribute('aria-selected')).toBe('true');
    expect(tabs[0]!.tabIndex).toBe(0);
    expect(tabs[1]!.tabIndex).toBe(-1);
    expect(screen.getByRole('tabpanel').getAttribute('aria-labelledby')).toBe('tab-wlan0');
    await fireEvent.click(tabs[1]!);
    expect(textOf('ipv4-wlan1')).toBe(t.netNoAddress);
    expect(textOf('signal-wlan1')).toContain(t.unavailableValue);
    es.send('metrics', snapshotAt(2, (s) => (s.network = [...structuredClone(wifiNoSignal), structuredClone(ethernetOnly[0]!)])));
    await vi.waitFor(() => expect(screen.getByTestId('tab-wlan1').getAttribute('aria-selected')).toBe('true'));
    expect(screen.getByTestId('iface-wlan1')).toBeTruthy();
  });

  it('names a tab by its kind alone where there is one of it', () => {
    const wlan = structuredClone(wifiNoSignal[0]!);
    const eth = structuredClone(ethernetOnly[0]!);
    const tun = { ...eth, name: 'tailscale0', kind: 'other' };
    const all = [eth, wlan, tun];
    expect(all.map((n) => interfaceName(n, all))).toEqual(['Ethernet', 'WLAN', 'Tailscale']);
  });

  it('the tabs follow the arrow keys, Home and End, and move the focus', async () => {
    await open(metricsWith((m) => (m.network = [...structuredClone(wifiNoSignal), structuredClone(ethernetOnly[0]!)])));
    const tab = (name: string) => screen.getByTestId('tab-' + name);
    await fireEvent.keyDown(tab('wlan0'), { key: 'ArrowRight' });
    expect(tab('wlan1').getAttribute('aria-selected')).toBe('true');
    expect(document.activeElement).toBe(tab('wlan1'));
    await fireEvent.keyDown(tab('wlan1'), { key: 'End' });
    expect(tab('eth0').getAttribute('aria-selected')).toBe('true');
    await fireEvent.keyDown(tab('eth0'), { key: 'ArrowRight' });
    expect(tab('wlan0').getAttribute('aria-selected')).toBe('true');
    await fireEvent.keyDown(tab('wlan0'), { key: 'ArrowLeft' });
    expect(tab('eth0').getAttribute('aria-selected')).toBe('true');
    await fireEvent.keyDown(tab('eth0'), { key: 'Home' });
    expect(tab('wlan0').getAttribute('aria-selected')).toBe('true');
    await fireEvent.keyDown(tab('wlan0'), { key: 'a' });
    expect(tab('wlan0').getAttribute('aria-selected')).toBe('true');
  });

  it('an answer from a service before N1 (no prefixes, no signal) shows the plain addresses', async () => {
    await open(
      metricsWith((m) => {
        for (const n of m.network) {
          delete n.ipv4_cidr;
          delete n.ipv6_cidr;
          delete n.signal;
        }
      }),
    );
    expect(textOf('ipv4-wlan0')).toBe('192.0.2.15');
    expect(textOf('ipv6-wlan0')).toBe('2001:db8::15');
    expect(textOf('signal-wlan0')).toContain(t.unavailableValue);
  });

  it('hidden addresses and a hidden router: no note anywhere, the address itself never shown (D-C132)', async () => {
    await open(
      metricsWith((m) => {
        m.network = structuredClone(hiddenAddresses);
        m.routing = structuredClone(hiddenRouting);
      }),
    );
    const page = screen.getByTestId('network-page').textContent ?? '';
    expect(page).not.toMatch(/verborgen|Hardwareadresse/);
    expect(textOf('route-ipv6')).toBe('Router über wlan0');
    setLang('en');
    await Promise.resolve();
    expect(screen.getByTestId('network-page').textContent ?? '').not.toMatch(/hidden|hardware address/i);
  });

  it('the servers behind a local resolver stand alone, without a sentence about the resolver', async () => {
    await open(metricsWith((m) => (m.routing = structuredClone(behindStubRouting))));
    expect(textOf('dns-servers')).toBe('198.51.100.53');
    expect(textOf('dns-ipv6')).toBe('2001:db8:2::53');
  });

  it('no network interface: the empty state', async () => {
    await open(metricsWith((m) => (m.network = [])));
    expect(textOf('no-network')).toBe(t.netNone);
  });

  it('loading, and a failed first read with the connection down: the states', async () => {
    stubMetrics(null);
    render(Network);
    expect(screen.getByRole('status').textContent).toContain(t.netPageLoading);
    await vi.waitFor(() => expect(FakeEventSource.instances.length).toBeGreaterThan(0));
    FakeEventSource.last.fail();
    expect((await screen.findByRole('alert')).textContent).toContain(t.netPageLoadError);
  });

  it('follows the stream: a new signal replaces the old one', async () => {
    const es = await open();
    es.send('metrics', snapshotAt(2, (s) => (s.network[0]!.signal = { level_dbm: -75, link_quality: 30 })));
    await vi.waitFor(() => expect(textOf('signal-wlan0')).toBe('-75 dBm, Linkqualität 30 (schwach)'));
  });

  it('shows no hardware address and no SSID', async () => {
    await open();
    const page = screen.getByTestId('network-page').textContent ?? '';
    expect(page).not.toMatch(/[0-9a-f]{2}(:[0-9a-f]{2}){5}/i);
    expect(page).not.toMatch(/SSID/i);
  });
});

// ---- the card "Fernzugriff" (contract 11.1, D-C132) ----

const tailscale = {
  id: 'tailscale',
  name_key: 'plg.tailscale.name',
  state: 'active',
  failures: 0,
  host_software: ['tailscale'],
  contributions: [{ point: 'section', page: 'network', view: 'network' }],
  texts: { de: { 'plg.tailscale.name': 'Tailscale' }, en: { 'plg.tailscale.name': 'Tailscale' } },
};

/** The metrics, the plugin list and the providers, each from its own route. */
function stubAll(providers: unknown, plugins: unknown[] = [tailscale], anyAvailable = true) {
  const answer = (url: string): unknown => {
    if (url.startsWith('/api/v1/plugins/connectivity')) return providers;
    if (url.startsWith('/api/v1/plugins')) return { schema_version: 1, system: 'ok', any_available: anyAvailable, plugins };
    return piMetrics;
  };
  const fn = vi.fn().mockImplementation(async (url: string) =>
    providers === 'down' && url.startsWith('/api/v1/plugins/connectivity') ? new Response('{}', { status: 503 }) : new Response(JSON.stringify(answer(url))),
  );
  vi.stubGlobal('fetch', fn);
  return fn;
}

async function openRemote(providers: unknown, plugins?: unknown[], anyAvailable?: boolean) {
  const fn = stubAll(providers, plugins, anyAvailable);
  await loadPlugins();
  render(Network);
  await screen.findByTestId('interfaces');
  FakeEventSource.last.open();
  return fn;
}

const provider = (over: Record<string, unknown> = {}) => ({
  schema_version: 1,
  providers: [{ id: 'tailscale', read: 'ok', state: 'connected', object_state: 'managed', addresses: ['fd7a:115c:a1e0::7', '100.64.0.7'], interface: 'tailscale0', network: 'example.net', stale: false, ...over }],
});

describe('remote access card', () => {
  it('a connected provider: its name, the word, the IPv4 address with a copy button and the link to its tab', async () => {
    const fn = await openRemote(provider());
    const row = await screen.findByTestId('remote-tailscale');
    await vi.waitFor(() => expect(within(row).getByText(de['remoteState.connected'])).toBeTruthy());
    expect(within(row).getByText('Tailscale')).toBeTruthy();
    expect(textOf('remote-address-tailscale')).toBe('100.64.0.7');
    expect(within(row).getByRole('button', { name: 'fd7a:115c:a1e0::7 kopieren'.replace('fd7a:115c:a1e0::7', '100.64.0.7') })).toBeTruthy();
    expect(screen.getByTestId('remote-details-tailscale').getAttribute('href')).toBe('#/network/tailscale');
    // Asked once when the page opens; no timer.
    const asked = () => fn.mock.calls.filter(([u]) => String(u).startsWith('/api/v1/plugins/connectivity')).length;
    expect(asked()).toBe(1);
    await new Promise((r) => setTimeout(r, 50));
    expect(asked()).toBe(1);
  });

  it('every other state has its word and the same link; an unread provider says Nicht lesbar', async () => {
    for (const [over, word] of [
      [{ state: 'needs_login', addresses: [] }, de['remoteState.needs_login']],
      [{ state: 'not_installed', addresses: [] }, de['remoteState.not_installed']],
      [{ state: 'stopped', addresses: [] }, de['remoteState.stopped']],
      [{ state: 'error', addresses: [] }, de['remoteState.error']],
      // Software that Oarfish did not set up is no fault.
      [{ state: 'error', object_state: 'foreign', addresses: [] }, de['remoteState.foreign']],
      [{ read: 'unavailable', state: undefined, addresses: [] }, de['remoteState.unreadable']],
    ] as const) {
      await openRemote(provider(over));
      const row = await screen.findByTestId('remote-tailscale');
      await vi.waitFor(() => expect(within(row).getByText(word)).toBeTruthy());
      expect(screen.queryByTestId('remote-address-tailscale')).toBeNull();
      expect(screen.getByTestId('remote-details-tailscale')).toBeTruthy();
      cleanup();
      forgetPlugins();
    }
  });

  it('no provider: one sentence and the link to the extensions; none when no plugin fits', async () => {
    await openRemote({ schema_version: 1, providers: [] }, []);
    expect((await screen.findByTestId('remote-none')).textContent).toBe(de.netRemoteNone);
    expect(screen.getByRole('link', { name: de.netRemoteAdd }).getAttribute('href')).toBe('#/plugins');
    cleanup();
    forgetPlugins();
    await openRemote('down', [], false);
    expect((await screen.findByTestId('remote-none')).textContent).toBe(de.netRemoteNone);
    expect(screen.queryByRole('link', { name: de.netRemoteAdd })).toBeNull();
  });

  it('refuses a provider answer of the wrong shape', async () => {
    await openRemote({ schema_version: 1, providers: [{ id: 'tailscale', read: 'ok', state: 'flying', addresses: [], stale: false }] }, []);
    expect(await screen.findByTestId('remote-none')).toBeTruthy();
  });

});

describe('the tab of a plugin (D-C156)', () => {
  const view = { schema_version: 1, read_at: '2026-12-20T10:00:00Z', stale: false, elements: [{ type: 'text', text_key: 'plg.tailscale.x' }] };
  const plugin = { ...tailscale, texts: { de: { ...tailscale.texts.de, 'plg.tailscale.x': 'Von Oarfish eingerichtet' }, en: tailscale.texts.en } };
  const tunnel = { ...structuredClone(ethernetOnly[0]!), name: 'tailscale0', kind: 'other', ipv4: ['100.64.0.7'], ipv4_cidr: ['100.64.0.7/32'] };
  // The renderer is a chunk of its own. Loading it the first time is not part
  // of what the tests wait for.
  beforeAll(async () => void (await loadRenderer()), 30_000);

  let connectivity = 0;

  async function openWith(body: MetricsResponse, props: { section?: string } = {}, providers = provider()): Promise<FakeEventSource> {
    connectivity = 0;
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url.startsWith('/api/v1/plugins/connectivity')) {
          connectivity += 1;
          return new Response(JSON.stringify(providers));
        }
        if (url.startsWith('/api/v1/plugins/view')) return new Response(JSON.stringify(view));
        if (url.startsWith('/api/v1/plugins/control')) return new Response(JSON.stringify({ object_state: 'managed', code: 'success', state: 'Running', connected: true, actions: ['down', 'logout'] }));
        if (url.startsWith('/api/v1/plugins/')) return new Response('{}', { status: 503 });
        if (url.startsWith('/api/v1/plugins')) return new Response(JSON.stringify({ schema_version: 1, system: 'ok', any_available: true, plugins: [plugin] }));
        return new Response(JSON.stringify(body));
      }),
    );
    await loadPlugins();
    render(Network, props);
    await screen.findByTestId('interfaces');
    FakeEventSource.last.open();
    return FakeEventSource.last;
  }

  it('is the tab of its interface, with the values of the interface, the section and the management', async () => {
    await openWith(metricsWith((m) => m.network.push(structuredClone(tunnel))));
    expect(screen.getAllByRole('tab').map((b) => b.textContent?.trim())).toEqual(['WLAN', 'Tailscale']);
    expect(screen.queryByTestId('plg-frame-tailscale-section')).toBeNull();
    // The link in the card "Mesh-VPN" opens the tab.
    await fireEvent.click(await screen.findByTestId('remote-details-tailscale'));
    expect(screen.getByTestId('tab-tailscale0').getAttribute('aria-selected')).toBe('true');
    expect(textOf('ipv4-tailscale0')).toBe('100.64.0.7/32');
    expect(await screen.findByText('Von Oarfish eingerichtet')).toBeTruthy();
    expect(screen.getByRole('heading', { level: 3, name: de.netManage })).toBeTruthy();
    expect(await screen.findByTestId('ctl-down')).toBeTruthy();
  });

  it('has a tab of its own without the interface, opened by the address; the part stays when the interface appears', async () => {
    const es = await openWith(piMetrics, { section: 'tailscale' });
    expect(screen.getByTestId('tab-tailscale').getAttribute('aria-selected')).toBe('true');
    expect(screen.queryByTestId('advanced')).toBeNull();
    const part = await screen.findByTestId('plg-frame-tailscale-section');
    es.send('metrics', snapshotAt(2, (s) => s.network.push(structuredClone(tunnel))));
    await vi.waitFor(() => expect(screen.getByTestId('tab-tailscale0').getAttribute('aria-selected')).toBe('true'));
    expect(screen.getByTestId('plg-frame-tailscale-section')).toBe(part);
    expect(textOf('ipv4-tailscale0')).toBe('100.64.0.7/32');
    expect(connectivity).toBe(1);
  });

  it('a tunnel whose software is stopped says Getrennt, although the kernel calls the link up', async () => {
    await openWith(
      metricsWith((m) => m.network.push({ ...structuredClone(tunnel), state: 'up', ipv4: [], ipv4_cidr: [] })),
      { section: 'tailscale' },
      provider({ state: 'stopped', addresses: [] }),
    );
    await vi.waitFor(() => expect(textOf('state-tailscale0')).toBe(de['remoteState.stopped']));
  });

  it('an address of a plugin without a section here shows the interface of the default route', async () => {
    await openWith(metricsWith((m) => m.network.push(structuredClone(tunnel))), { section: 'other' });
    expect(screen.getByTestId('tab-wlan0').getAttribute('aria-selected')).toBe('true');
  });
});

describe('signal word (proposal: good from -60 dBm, fair from -70 dBm, weak below)', () => {
  it('maps the thresholds', () => {
    expect([-30, -60, -61, -70, -71, -100].map(signalWord)).toEqual(['good', 'good', 'fair', 'fair', 'weak', 'weak']);
    expect(signalWord(null)).toBeNull();
  });
});

describe('network page: the settings area (D-C171)', () => {
  afterEach(() => {
    location.hash = '';
  });

  it('keeps the values at #/network and shows the settings at #/network/settings', async () => {
    await open();
    const nav = screen.getByRole('list', { name: t.netAreasLabel });
    expect(within(nav).getByRole('link', { name: t.netAreaOverview }).getAttribute('aria-current')).toBe('page');
    expect(screen.queryByTestId('network-settings')).toBeNull();

    location.hash = '#/network/settings';
    window.dispatchEvent(new HashChangeEvent('hashchange'));
    expect(await screen.findByTestId('network-settings')).toBeTruthy();
    expect(screen.queryByTestId('network-page')).toBeNull();
    expect(within(nav).getByRole('link', { name: t.netAreaSettings }).getAttribute('aria-current')).toBe('page');
  });
});
