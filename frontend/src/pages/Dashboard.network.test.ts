// The network tile of the Dashboard (mockup V3.1): the active interface, its address and, when a mesh VPN plugin
// provides one, its state. The detail (every interface, rates, default route, DNS) is on the page Netzwerk.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, waitFor, within } from '@testing-library/svelte';
import Dashboard from './Dashboard.svelte';
import { t } from '../lib/i18n';
import Device from './Device.svelte';
import { installMetricsMock, metricsScenarioNames } from '../dev/metricsMock';
import { installFakes, metricsWith, openDashboard, stubMetrics } from '../lib/harness.fake';
import { setLang } from '../lib/lang.svelte';
import { ethernetOnly, ethernetRouting, piMetrics, piRouting, piSnapshot, noRouteRouting } from '../lib/metrics.fixtures';
import { isSnapshot } from '../lib/metrics';
import { remoteAnswer } from '../dev/remote.fixtures';
import { forgetPlugins } from '../lib/plugins.svelte';

beforeEach(installFakes);
afterEach(() => {
  cleanup();
  setLang('de');
  vi.unstubAllGlobals();
});

const row = (testid: string) => screen.getByTestId(testid).textContent?.replace(/\s+/g, ' ').trim();
const tile = () => document.querySelector('section[aria-labelledby="network-heading"]') as HTMLElement;

/** The metrics route answers with the body, the plugin route of the mesh VPN with the providers (null: not found). */
function stubWithMesh(body: unknown, providers: unknown[] | null) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) =>
      url.startsWith('/api/v1/plugins/connectivity')
        ? providers === null
          ? new Response('{}', { status: 404 })
          : new Response(JSON.stringify({ schema_version: 1, providers }))
        : new Response(JSON.stringify(body)),
    ),
  );
}

const tailscale = (state: string, extra: Record<string, unknown> = {}) => ({
  id: 'tailscale',
  read: 'ok',
  state,
  addresses: ['100.64.0.7'],
  stale: false,
  ...extra,
});

describe('network tile', () => {
  it('shows the interface of the default route, its kind and address, and no mesh VPN without a plugin', async () => {
    await openDashboard(() => render(Dashboard));
    expect(tile().textContent).toContain(t.netHeading);
    expect(screen.getByTestId('network-wlan0').textContent).toContain('WLAN');
    expect(row('net-interface')).toBe('wlan0');
    expect(row('net-address')).toBe('192.0.2.15');
    expect(screen.queryByTestId('mesh-state')).toBeNull();
    // Rates, routes, DNS and the other interfaces belong to the page Netzwerk.
    expect(screen.queryByTestId('routing')).toBeNull();
    expect(screen.queryByTestId('rx-wlan0')).toBeNull();
    expect((screen.getByTestId('net-page-link') as HTMLAnchorElement).getAttribute('href')).toBe('#/network');
  });

  it('follows the default route to a wired interface', async () => {
    await openDashboard(
      () => render(Dashboard),
      metricsWith((m) => {
        m.network = [...structuredClone(piSnapshot.network), ...structuredClone(ethernetOnly)];
        m.routing = structuredClone(ethernetRouting);
      }),
    );
    expect(screen.getByTestId('network-eth0').textContent).toContain('Ethernet');
    expect(row('net-address')).toBe('198.51.100.40');
    expect(screen.queryByTestId('network-wlan0')).toBeNull();
  });

  it('takes the first interface with a link when there is no default route, and says "Kein Link" when none has one', async () => {
    await openDashboard(
      () => render(Dashboard),
      metricsWith((m) => (m.routing = structuredClone(noRouteRouting))),
    );
    expect(screen.getByTestId('network-wlan0')).toBeTruthy();
    cleanup();
    await openDashboard(
      () => render(Dashboard),
      metricsWith((m) => {
        m.network[0]!.link_up = false;
        m.network[0]!.state = 'down';
        m.routing = structuredClone(noRouteRouting);
      }),
    );
    expect(row('net-none')).toBe(t['linkState.down']);
  });

  it('shows an empty state without any interface', async () => {
    await openDashboard(
      () => render(Dashboard),
      metricsWith((m) => (m.network = [])),
    );
    expect(row('no-network')).toBe(t.netNone);
  });

  it('shows "Aktiv" while a mesh VPN is connected, and its other states by their words', async () => {
    stubWithMesh(piMetrics, [tailscale('connected')]);
    render(Dashboard);
    await screen.findByTestId('dashboard');
    await waitFor(() => expect(row('mesh-state')).toBe(t.netMeshActive));
    expect(within(tile()).getByText(t.netMesh)).toBeTruthy();
    cleanup();

    stubWithMesh(piMetrics, [tailscale('needs_login')]);
    render(Dashboard);
    await waitFor(() => expect(row('mesh-state')).toBe(t['remoteState.needs_login']));
  });

  it('shows Tailscale in the network tile with its address, and draws no card of its own for it', async () => {
    forgetPlugins();
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => remoteAnswer('connected', new URL(url, 'http://x')) ?? new Response(JSON.stringify(piMetrics))),
    );
    render(Dashboard);
    await screen.findByTestId('dashboard');
    await waitFor(() => expect(row('mesh-state')).toBe(t.netMeshActive));
    expect(row('mesh-address')).toBe('100.64.0.7');
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.queryByRole('heading', { name: 'Tailscale' })).toBeNull();
    expect(document.querySelector('.pair')!.children).toHaveLength(1); // only the Hardware card
    forgetPlugins();
  });

  it('shows no mesh VPN row when the plugin is not installed, cannot be read, or does not exist', async () => {
    for (const providers of [[tailscale('not_installed')], [{ id: 'tailscale', read: 'unavailable', addresses: [], stale: false }], [], null]) {
      stubWithMesh(piMetrics, providers);
      render(Dashboard);
      await screen.findByTestId('dashboard');
      await waitFor(() => expect(screen.getByTestId('net-address')).toBeTruthy());
      expect(screen.queryByTestId('mesh-state')).toBeNull();
      cleanup();
    }
  });

  it('is in English too', async () => {
    setLang('en');
    stubMetrics(piMetrics);
    render(Dashboard);
    await screen.findByTestId('dashboard');
    expect(within(tile()).getByText('Interface')).toBeTruthy();
    expect(within(tile()).getByText('IP address')).toBeTruthy();
  });

  it('rejects a routing part of the wrong shape', () => {
    const bad: unknown[] = [
      null,
      {},
      { ...piRouting, ipv4: { ...piRouting.ipv4, gateway: 5 } },
      { ...piRouting, ipv6: { ...piRouting.ipv6, gateway_hidden: 'no' } },
      { ...piRouting, dns: { ...piRouting.dns, servers: [{ address: 1, local: false }] } },
      { ...piRouting, dns: { ...piRouting.dns, servers: 'x' } },
      { ...piRouting, dns: { ...piRouting.dns, hidden: null } },
      { ...piRouting, dns: { status: 'found', servers: [{ address: '192.0.2.53' }], hidden: 0 } },
    ];
    for (const routing of bad) expect(isSnapshot({ ...piSnapshot, routing }), JSON.stringify(routing)).toBe(false);
  });
});

// ---- the development scenario mode (task N0, docs/DEVELOPMENT.md) ---------------------

describe('network scenario mode', () => {
  it('has the scenarios of docs/DEVELOPMENT.md, and refuses an unknown name', () => {
    expect(metricsScenarioNames()).toEqual([
      'network-route-dns',
      'network-no-route',
      'network-dns-stub',
      'network-hidden',
      'network-unreadable',
      'device-memory-unknown',
      'device-board-sensors', 'device-three-drives', 'device-six-drives',
      'network-wifi-signal',
      'network-ethernet-only',
      'network-resolver-stub',
      'network-hidden-addresses',
      'network-none',
      'network-tailscale',
      'network-tailscale-login',
      'network-no-remote',
      'storage-reference',
      'storage-removable',
      'storage-nearly-full',
      'dashboard-loading',
      'dashboard-error',
      'dashboard-empty',
      'dashboard-stale',
      'dashboard-lost',
      'dashboard-alerts',
    ]);
    expect(installMetricsMock('not-a-scenario')).toBe(false);
  });

  const states: Record<string, () => Promise<unknown>> = {
    'dashboard-loading': () => screen.findByTestId('dashboard-loading'),
    'dashboard-error': () => screen.findByText(t.dashboardLoadError),
    'dashboard-empty': () => screen.findByTestId('no-network'),
    'dashboard-stale': () => screen.findByTestId('dashboard'),
    'dashboard-lost': () => screen.findByTestId('connection-notice', {}, { timeout: 2000 }),
    'dashboard-alerts': () => screen.findByText(`${t.alertsHeading} (3)`),
  };
  for (const [name, shows] of Object.entries(states)) {
    it(`scenario ${name} shows its state`, async () => {
      vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 404 })));
      const realES = window.EventSource;
      try {
        expect(installMetricsMock(name)).toBe(true);
        render(Dashboard);
        expect(await shows()).toBeTruthy();
      } finally {
        window.EventSource = realES;
      }
    });
  }

  for (const name of metricsScenarioNames().filter((n) => !n.startsWith('dashboard-'))) {
    it(`scenario ${name} renders the network tile from the stream`, async () => {
      vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 404 })));
      const realES = window.EventSource;
      try {
        expect(installMetricsMock(name)).toBe(true);
        render(Dashboard);
        await screen.findByTestId('dashboard', {}, { timeout: 2000 });
        const tile = document.querySelector('section[aria-labelledby="network-heading"]') as HTMLElement;
        expect(tile.querySelector('[data-testid="net-page-link"], [data-testid="no-network"]')).not.toBeNull();
      } finally {
        window.EventSource = realES;
      }
    });
  }

  it('scenario device-memory-unknown shows the Gerät page without an installed size', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 404 })));
    expect(installMetricsMock('device-memory-unknown')).toBe(true);
    render(Device);
    await screen.findByText('Synthetic Board A1');
    expect(row('memory')).toBe('7970 MiB');
    cleanup();
    expect(installMetricsMock('network-route-dns')).toBe(true);
    render(Device);
    await screen.findByText('Raspberry Pi Zero 2 W Rev 1.0');
    expect(row('memory')).toBe('512 MiB (406 MiB nutzbar)');
  });
});
