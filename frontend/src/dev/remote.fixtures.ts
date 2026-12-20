// Synthetic answers of the plugin routes for the page Netzwerk with Tailscale
// (D-C132, docs/DEVELOPMENT.md); a fixture file, so the check for device names in production code (D-C43) leaves it out: the plugin list, the card "Fernzugriff", the
// section on the sub-page and the core's controls beside it. Only the
// development scenario mode imports this file (dev/metricsMock.ts). Synthetic
// data only: the documentation and shared address ranges and example.net.

export type RemoteScenario = 'connected' | 'needs_login' | 'none';

const texts = {
  de: {
    'plg.tailscale.name': 'Tailscale',
    'plg.tailscale.summary': 'Richtet Tailscale ein und zeigt, ob es läuft. Oarfish funktioniert auch ohne.',
    'plg.tailscale.object.managed': 'Von Oarfish eingerichtet',
    'plg.tailscale.state.connected': 'Verbunden',
    'plg.tailscale.state.needs_login': 'Anmeldung nötig',
    'plg.tailscale.row.network': 'Netz',
    'plg.tailscale.row.node': 'Gerätename',
    'plg.tailscale.row.address': 'Adresse',
    'plg.tailscale.row.version': 'Version',
    'plg.tailscale.row.interface': 'Schnittstelle',
    'plg.tailscale.copy.address': 'Erste Adresse',
    'plg.tailscale.link.network': 'Zur Seite Netzwerk',
  },
  en: {
    'plg.tailscale.name': 'Tailscale',
    'plg.tailscale.summary': 'Sets up Tailscale and shows whether it runs. Oarfish works without it, too.',
    'plg.tailscale.object.managed': 'Set up by Oarfish',
    'plg.tailscale.state.connected': 'Connected',
    'plg.tailscale.state.needs_login': 'Sign-in needed',
    'plg.tailscale.row.network': 'Network',
    'plg.tailscale.row.node': 'Device name',
    'plg.tailscale.row.address': 'Address',
    'plg.tailscale.row.version': 'Version',
    'plg.tailscale.row.interface': 'Interface',
    'plg.tailscale.copy.address': 'First address',
    'plg.tailscale.link.network': 'To the page Network',
  },
};

const addresses = ['100.64.0.7', 'fd7a:115c:a1e0::7'];

function overview(s: RemoteScenario) {
  const active = s !== 'none';
  return {
    schema_version: 1,
    system: 'ok',
    any_available: true,
    plugins: [
      {
        id: 'tailscale',
        version: '0.1.0',
        name_key: 'plg.tailscale.name',
        summary_key: 'plg.tailscale.summary',
        state: active ? 'active' : 'available',
        failures: 0,
        host_software: active ? ['tailscale'] : undefined,
        contributions: active
          ? [
              { point: 'section', page: 'network', view: 'network' },
              { point: 'dashboard.card', view: 'card' },
            ]
          : [],
        texts,
      },
    ],
  };
}

function view(s: RemoteScenario, point: string) {
  const connected = s === 'connected';
  const state = { type: 'status', tone: connected ? 'success' : 'warning', label_key: connected ? 'plg.tailscale.state.connected' : 'plg.tailscale.state.needs_login' };
  const row = (label: string, value: string) => ({ label_key: 'plg.tailscale.row.' + label, value, mono: true });
  const link = { type: 'link_internal', label_key: 'plg.tailscale.link.network', page: 'network' };
  if (point === 'dashboard.card') {
    return [state, ...(connected ? [{ type: 'key_value', rows: [row('address', addresses[0]!), row('version', '1.106.6')] }] : []), link];
  }
  const rows = connected
    ? [row('network', 'example.net'), row('node', 'oarfish-test'), ...addresses.map((a) => row('address', a)), row('version', '1.106.6'), row('interface', 'tailscale0')]
    : [row('version', '1.106.6'), row('interface', 'tailscale0')];
  return [
    { type: 'status', tone: 'neutral', label_key: 'plg.tailscale.object.managed' },
    state,
    { type: 'key_value', rows },
    ...(connected ? [{ type: 'value_copy', label_key: 'plg.tailscale.copy.address', copy: addresses[0] }] : []),
  ];
}

const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });

/** The answer of a plugin route in this scenario, or null for a route it does not know. */
export function remoteAnswer(s: RemoteScenario, url: URL): Response | null {
  const connected = s === 'connected';
  switch (url.pathname) {
    case '/api/v1/plugins':
      return json(overview(s));
    case '/api/v1/plugins/connectivity':
      return json({
        schema_version: 1,
        providers:
          s === 'none'
            ? []
            : [
                {
                  id: 'tailscale',
                  read: 'ok',
                  state: connected ? 'connected' : 'needs_login',
                  object_state: 'managed',
                  addresses: connected ? addresses : [],
                  interface: 'tailscale0',
                  network: connected ? 'example.net' : undefined,
                  stale: false,
                },
              ],
      });
    case '/api/v1/plugins/view':
      return json({ schema_version: 1, read_at: new Date().toISOString(), stale: false, elements: view(s, url.searchParams.get('point') ?? '') });
    case '/api/v1/plugins/object':
      return json({
        object: { ref: 'tailscale', state: 'managed', version: '1.106.6', unit: 'tailscaled.service', confirmable: false, preflight: 'mock-preflight' },
        actions: ['remove', 'purge'],
      });
    case '/api/v1/plugins/control':
      return json({ object_state: 'managed', code: 'success', state: connected ? 'connected' : 'needs_login', connected, actions: connected ? ['down', 'logout'] : ['login_start'] });
    default:
      return null;
  }
}

/** The interfaces of the scenario: Wi-Fi with the default route, a wired one without a link, and the tunnel. */
export const tunnelInterface = {
  name: 'tailscale0',
  kind: 'other',
  state: 'up',
  link_up: true,
  speed_mbps: null,
  rx_bytes: 4194304,
  tx_bytes: 2097152,
  ipv4: ['100.64.0.7'],
  ipv6: ['fd7a:115c:a1e0::7'],
  ipv4_cidr: ['100.64.0.7/32'],
  ipv6_cidr: ['fd7a:115c:a1e0::7/128'],
  signal: null,
};

export const wiredWithoutLink = {
  name: 'eth0',
  kind: 'ethernet',
  state: 'down',
  link_up: false,
  speed_mbps: null,
  rx_bytes: 0,
  tx_bytes: 0,
  ipv4: [],
  ipv6: [],
  ipv4_cidr: [],
  ipv6_cidr: [],
  signal: null,
};
