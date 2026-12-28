// Development scenario mode for the Dashboard's network card and the Gerät
// page (task N0, docs/DEVELOPMENT.md).
//
// Only in the development server (import.meta.env.DEV) and only when the address
// has ?mock=<scenario>: a fake fetch layer answers the session route,
// /api/v1/metrics and /api/v1/device from the fixtures, and a fake EventSource
// sends a metrics event every 2 seconds, so the default routes, the DNS servers
// and the memory text can be seen without a device. Every other request passes
// through unchanged. The production build does not contain this file: main.ts
// imports it in a branch that Vite removes, and the build fails if the marker
// below appears in the output (vite.config.ts). Synthetic data only.
import { genericArm64, piZero2W } from '../lib/device.fixtures';
import type { Device } from '../lib/device';
import {
  behindStubRouting,
  criticalTemperatureAlert,
  ethernetOnly,
  ethernetRouting,
  hiddenAddresses,
  hiddenRouting,
  nearlyFullStorage,
  genericModeAlert,
  otherMounts,
  noRouteRouting,
  piMetrics,
  piRouting,
  piSnapshot,
  relevantStorageAlert,
  sixDrives,
  stubRouting,
  threeDrives,
  unreadableRouting,
  usbStick,
} from '../lib/metrics.fixtures';
import type { Alert, MetricsResponse, Routing, Snapshot } from '../lib/metrics';
import { installStorageMock, storageScenario } from './storageMock';
import { remoteAnswer, tunnelInterface, wiredWithoutLink, type RemoteScenario } from './remote.fixtures';

/** A unique string: the production build is checked for it. */
export const devMockMarker = 'oarfish-dev-mock';

interface Scenario {
  routing: Routing;
  device: Device;
  /** Parts of the snapshot that differ from the Pi fixture (the pages Netzwerk and Speicher). */
  snapshot?: Partial<Snapshot>;
  /** A state of the Dashboard that needs more than a value (VR1a). */
  state?: 'loading' | 'error' | 'stale' | 'lost';
  alerts?: Alert[];
  /** The plugin routes answer too (D-C132): Tailscale connected, waiting for a sign-in, or not installed. */
  remote?: RemoteScenario;
}

const withTunnel = (): Partial<Snapshot> => ({ network: [piSnapshot.network[0]!, wiredWithoutLink, tunnelInterface] });

/** The scenarios of docs/DEVELOPMENT.md, "Network card and Gerät page". */
const scenarios: Record<string, () => Scenario> = {
  'network-route-dns': () => ({ routing: piRouting, device: piZero2W }),
  'network-no-route': () => ({ routing: noRouteRouting, device: piZero2W }),
  'network-dns-stub': () => ({ routing: stubRouting, device: piZero2W }),
  'network-hidden': () => ({ routing: hiddenRouting, device: piZero2W }),
  'network-unreadable': () => ({ routing: unreadableRouting, device: piZero2W }),
  'device-memory-unknown': () => ({ routing: piRouting, device: genericArm64 }),
  // ---- fan, sensors and power on the page Hardware (step HW1) ----
  'device-board-sensors': () => ({
    routing: piRouting,
    device: { ...piZero2W, profile_list: { number: 0, skipped: 0 }, profile: { ...piZero2W.profile, sensors: ['cpu_temperature', 'fan', 'undervoltage'], supply_required_milliamps: 5000 } },
    snapshot: {
      temperatures: [
        ...piSnapshot.temperatures,
        { id: 'hwmon3_temp1', name: 'rp1_adc', source: 'hwmon', cpu: false, celsius: 57.2 },
        { id: 'hwmon2_temp1', name: 'nvme0', source: 'hwmon', cpu: false, celsius: 60.9 },
      ],
      fans: [{ id: 'hwmon4', rpm: 3115, percent: 29, starts_at_celsius: 50 }],
      power: { undervoltage: false, supply_max_milliamps: 3000, clock_battery_millivolts: 0 },
    },
  }),
  'device-three-drives': () => ({ routing: piRouting, device: piZero2W, snapshot: { disk_io: threeDrives } }),
  'device-six-drives': () => ({ routing: piRouting, device: piZero2W, snapshot: { disk_io: sixDrives } }),
  // ---- the page Netzwerk (task N1) ----
  'network-wifi-signal': () => ({ routing: piRouting, device: piZero2W }),
  'network-ethernet-only': () => ({ routing: ethernetRouting, device: piZero2W, snapshot: { network: ethernetOnly } }),
  'network-resolver-stub': () => ({ routing: behindStubRouting, device: piZero2W }),
  'network-hidden-addresses': () => ({ routing: piRouting, device: piZero2W, snapshot: { network: hiddenAddresses } }),
  'network-none': () => ({ routing: noRouteRouting, device: piZero2W, snapshot: { network: [] } }),
  // ---- the page Netzwerk with remote access (D-C132) ----
  'network-tailscale': () => ({ routing: piRouting, device: piZero2W, snapshot: withTunnel(), remote: 'connected' }),
  'network-tailscale-login': () => ({ routing: piRouting, device: piZero2W, remote: 'needs_login' }),
  'network-no-remote': () => ({ routing: piRouting, device: piZero2W, remote: 'none' }),
  // ---- the page Speicher (task ST1) ----
  'storage-reference': () => ({ routing: piRouting, device: piZero2W }),
  'storage-removable': () => ({ routing: piRouting, device: piZero2W, snapshot: { storage: [...piSnapshot.storage, usbStick], mounts: otherMounts } }),
  'storage-nearly-full': () => ({ routing: piRouting, device: piZero2W, snapshot: { storage: nearlyFullStorage() } }),
  // ---- the states of the Dashboard (VR1a) ----
  'dashboard-loading': () => ({ routing: piRouting, device: piZero2W, state: 'loading' }),
  'dashboard-error': () => ({ routing: piRouting, device: piZero2W, state: 'error' }),
  'dashboard-empty': () => ({ routing: noRouteRouting, device: piZero2W, snapshot: { temperatures: [], storage: [], network: [] } }),
  'dashboard-stale': () => ({ routing: piRouting, device: piZero2W, state: 'stale' }),
  'dashboard-lost': () => ({ routing: piRouting, device: piZero2W, state: 'lost' }),
  'dashboard-alerts': () => ({ routing: piRouting, device: piZero2W, alerts: [criticalTemperatureAlert, relevantStorageAlert, genericModeAlert] }),
};

/** The names, for the console hint and the documentation. */
export function metricsScenarioNames(): string[] {
  return Object.keys(scenarios);
}

const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
const session = { schema_version: 1, state: 'authenticated', username: 'admin-test', csrf_token: 'mock-csrf', idle_timeout_seconds: 3600 };

function reading(s: Scenario): MetricsResponse {
  const m = structuredClone(piMetrics);
  m.collected_at = new Date().toISOString();
  m.routing = structuredClone(s.routing);
  Object.assign(m, structuredClone(s.snapshot ?? {}));
  m.alerts = structuredClone(s.alerts ?? []);
  return m;
}

/** A stand-in for EventSource on /api/v1/events: opens, then one metrics event every 2 s. */
function fakeEventSource(s: Scenario) {
  return class MockEventSource {
    static readonly CLOSED = 2;
    readyState = 0;
    onopen: ((ev: Event) => void) | null = null;
    onerror: ((ev: Event) => void) | null = null;
    private listeners: Record<string, ((ev: MessageEvent<string>) => void)[]> = {};
    private timer: ReturnType<typeof setInterval> | undefined;

    constructor(_url: string) {
      setTimeout(() => {
        if (this.readyState === 2 || s.state === 'loading') return;
        if (s.state === 'error') {
          this.onerror?.(new Event('error'));
          return;
        }
        this.readyState = 1;
        this.onopen?.(new Event('open'));
        this.emit('history', piMetrics.history);
        this.emit('alerts', s.alerts ?? []);
        this.emit('metrics', reading(s));
        // Stale: open and silent. Lost: the connection breaks after the first value.
        if (s.state === 'lost') this.timer = setTimeout(() => this.onerror?.(new Event('error')), 500);
        else if (s.state !== 'stale') this.timer = setInterval(() => this.emit('metrics', reading(s)), 2000);
      }, 100);
    }

    addEventListener(type: string, listener: (ev: MessageEvent<string>) => void): void {
      (this.listeners[type] ??= []).push(listener);
    }

    close(): void {
      this.readyState = 2;
      clearInterval(this.timer);
    }

    private emit(type: string, data: unknown): void {
      const ev = new MessageEvent<string>(type, { data: JSON.stringify(data) });
      for (const l of this.listeners[type] ?? []) l(ev);
    }
  };
}

const mockProcesses = [
  { name: 'homeassistant', cpu_percent: 4.2, memory_bytes: 137 * 1048576 },
  { name: 'node-red', cpu_percent: 1.8, memory_bytes: 55 * 1048576 },
  { name: 'podman', cpu_percent: 0.9, memory_bytes: 35 * 1048576 },
  { name: 'oarfish', cpu_percent: 0.6, memory_bytes: 23 * 1048576 },
  { name: 'mosquitto', cpu_percent: 0.4, memory_bytes: 9 * 1048576 },
];

/** Replaces window.fetch and window.EventSource for these routes. Unknown scenario: nothing is replaced. */
export function installMetricsMock(name: string): boolean {
  const drives = storageScenario(name);
  const make = drives ? () => ({ routing: piRouting, device: piZero2W, snapshot: drives }) : scenarios[name];
  if (!make) return false;
  const s: Scenario = make();
  const real = window.fetch.bind(window);
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const href = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
    const url = new URL(href, location.href);
    const method = (init?.method ?? (input instanceof Request ? input.method : 'GET')).toUpperCase();
    if (url.origin === location.origin && method === 'GET') {
      if (url.pathname === '/api/v1/session') return json(session);
      if (url.pathname === '/api/v1/metrics') {
        if (s.state === 'loading') return new Promise<Response>(() => {});
        if (s.state === 'error') throw new TypeError('offline');
        return json(reading(s));
      }
      if (url.pathname === '/api/v1/device') return json(s.device);
      if (url.pathname === '/api/v1/processes') return json({ schema_version: 1, processes: mockProcesses });
      if (s.remote) {
        const answer = remoteAnswer(s.remote, url);
        if (answer) return answer;
      }
    }
    return real(input, init);
  };
  installStorageMock(name);
  window.EventSource = fakeEventSource(s) as unknown as typeof EventSource;
  console.info(`[${devMockMarker}] metrics scenario "${name}"`);
  return true;
}
