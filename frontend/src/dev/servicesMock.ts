// Development scenario mode for the Activity page (G7.4 and G7.5,
// docs/DEVELOPMENT.md).
//
// Only in the development server (import.meta.env.DEV) and only when the address
// has ?mock=<scenario>: a fake fetch layer answers the session route, the three
// services routes, the power routes and /healthz from the fixtures, so every
// state of the page can be seen without a device. The power routes and
// /healthz are always answered here in a scenario of this file: no scenario
// sends a reboot or shutdown anywhere, and the status view never reaches a real
// device. Every other request passes through unchanged. The
// production build does not contain this file: main.ts imports it in a branch
// that Vite removes, and the build fails if the marker below or the name of the
// installer appears in the output (vite.config.ts). Synthetic data only.
import {
  brokerMissingList,
  done,
  failedList,
  longList,
  modesUnavailableList,
  noAction,
  noFailedList,
  pendingList,
  running,
  sampleList,
  transitionList,
} from '../lib/services.fixtures';
import type { ActionState, ServicesList } from '../lib/services';
import { everyWaitingKind, powerState } from '../lib/power.fixtures';
import { piMetrics } from '../lib/metrics.fixtures';
import type { PowerState } from '../lib/power';

/** A unique string: the production build is checked for it. */
export const devMockMarker = 'oarfish-dev-mock';

type ListReply = ServicesList | 'hang' | 'network' | 'systemd' | 'unauthorized';

/** The answer of POST /api/v1/power: accepted, or a typed error. */
type PowerReply = 'accepted' | { status: number; code: string; retryAfter?: number };

interface PowerScenario {
  /** GET /api/v1/power; null: derived from the list (its broker_available, nothing waiting). */
  state: PowerState | null;
  post: PowerReply;
  /** The answers of GET /healthz after an accepted request, one per poll (5 s); the last one stays. */
  health: boolean[];
}

interface Scenario {
  list: ListReply;
  /** Lists answered before list, one per read (the start modes pending, ADR 0011 A9). */
  first?: ServicesList[];
  /** What the action reads answer after the owner clicks an action, in order; the last one stays. */
  after: (unit: string, action: string) => ActionState[];
  power?: Partial<PowerScenario>;
  /** The administration mode starts closed: an action asks for the password first (ADR 0014 S3). */
  adminClosed?: boolean;
}

/** A restart: two answers before the service stops, three failed polls, then the device is back. */
const rebootHealth = [true, true, false, false, false, true];

const flow = (code: string, extra: Record<string, unknown> = {}) => (unit: string, action: string) => [
  running(unit, action),
  running(unit, action),
  running(unit, action),
  done(unit, action, code, extra),
];

const success = (unit: string, action: string) =>
  flow('success', { state: action === 'stop' ? 'inactive' : 'active' })(unit, action);

/** The scenarios of docs/UI.md, "Activity page". */
const scenarios: Record<string, () => Scenario> = {
  loading: () => ({ list: 'hang', after: success }),
  'load-error': () => ({ list: 'network', after: success }),
  'systemd-unavailable': () => ({ list: 'systemd', after: success }),
  list: () => ({ list: sampleList(), after: success }),
  'list-long': () => ({ list: longList(), after: success }),
  'list-filtered-empty': () => ({ list: noFailedList(), after: success }),
  'list-with-failed': () => ({ list: failedList(), after: success }),
  'list-in-transition': () => ({ list: transitionList(), after: success }),
  'broker-unavailable': () => ({ list: brokerMissingList(), after: success }),
  'start-modes-pending': () => ({ list: sampleList(), first: [pendingList(), pendingList()], after: success }),
  'start-modes-pending-long': () => ({ list: pendingList(), after: success }),
  'start-modes-unavailable': () => ({ list: modesUnavailableList(), after: success }),
  'action-flow': () => ({ list: sampleList(), after: success }),
  'action-timeout': () => ({ list: sampleList(), after: flow('timeout', { state: 'activating' }) }),
  'action-rate-limited': () => ({ list: sampleList(), after: flow('rate_limited', { retry_after_s: 37 }) }),
  'action-oneshot-refused': () => ({ list: sampleList(), after: flow('unit_oneshot') }),
  'action-restart-only-note': () => ({ list: sampleList(), after: success }),
  'action-denied-row': () => ({ list: sampleList(), after: success }),
  'session-lost': () => ({ list: 'unauthorized', after: success }),
  // ---- restart and shutdown (G7.5) ----
  'power-dialog-reboot': () => ({ list: sampleList(), after: success }),
  'power-dialog-shutdown': () => ({ list: sampleList(), after: success }),
  'power-waiting-list': () => ({ list: sampleList(), after: success, power: { state: powerState(everyWaitingKind()) } }),
  'power-admin-closed': () => ({ list: sampleList(), after: success, adminClosed: true }),
  'power-too-early': () => ({ list: sampleList(), after: success, power: { post: { status: 409, code: 'too_early' } } }),
  'admin-dialog': () => ({ list: sampleList(), after: success, adminClosed: true }),
  'power-update-running': () => ({
    list: sampleList(),
    after: success,
    power: { state: powerState([{ kind: 'update_running' }]), post: { status: 409, code: 'update_running' } },
  }),
  'power-already-requested': () => ({ list: sampleList(), after: success, power: { post: { status: 409, code: 'already_requested' } } }),
  'power-broker-unavailable': () => ({ list: brokerMissingList(), after: success }),
  'power-reboot-flow': () => ({ list: sampleList(), after: success, power: { health: rebootHealth } }),
  'power-reboot-too-long': () => ({ list: sampleList(), after: success, power: { health: [true, false] } }),
  'power-shutdown-flow': () => ({ list: sampleList(), after: success, power: { health: [true, false] } }),
  'power-session-lost': () => ({ list: sampleList(), after: success, power: { post: { status: 401, code: 'unauthenticated' } } }),
};

/** The names, for the console hint and the documentation. */
export function servicesScenarioNames(): string[] {
  return Object.keys(scenarios);
}

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
const apiError = (status: number, code: string) => json({ error: { code, message: 'mock', recovery: 'mock', correlation_id: 'mock' } }, status);

const session = { schema_version: 1, state: 'authenticated', username: 'admin-test', csrf_token: 'mock-csrf', idle_timeout_seconds: 3600 };

function later<T>(value: T, signal?: AbortSignal | null): Promise<T> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => resolve(value), 150);
    signal?.addEventListener('abort', () => {
      clearTimeout(timer);
      reject(new DOMException('aborted', 'AbortError'));
    });
  });
}

interface Mock {
  s: Scenario;
  signedOut: boolean;
  /** The administration mode is open. A password "falsch" or "wrong" is refused, "viele" is rate limited, any other opens it. */
  admin: boolean;
  actions: ActionState[];
  /** GET /healthz answers still to come after an accepted power request; null before it. */
  health: boolean[] | null;
}

function powerOf(s: Scenario): PowerScenario {
  const l = s.list;
  const derived = powerState([], typeof l === 'object' ? l.broker_available : true);
  return { state: s.power?.state ?? derived, post: s.power?.post ?? 'accepted', health: s.power?.health ?? rebootHealth };
}

async function answer(m: Mock, method: string, path: string, body: Record<string, unknown>, signal?: AbortSignal | null): Promise<Response | null> {
  if (path === '/api/v1/session') {
    if (method === 'POST') m.signedOut = false;
    if (method === 'DELETE') m.signedOut = true;
    const admin = { open: m.admin, remaining_seconds: m.admin ? 900 : 0 };
    return later(json(m.signedOut ? { schema_version: 1, state: 'login_required' } : { ...session, admin }), signal);
  }
  if (path === '/api/v1/admin' && method === 'POST') {
    if (body.password === 'falsch' || body.password === 'wrong') return later(apiError(403, 'wrong_password'), signal);
    if (body.password === 'viele') return later(json({ error: { code: 'rate_limited', message: 'mock', recovery: 'mock', correlation_id: 'mock', retry_after_seconds: 8 } }, 429), signal);
    m.admin = true;
    return later(json({ schema_version: 1, admin: { open: true, remaining_seconds: 900 } }), signal);
  }
  if (path === '/api/v1/admin' && method === 'DELETE') {
    m.admin = false;
    return later(json({ schema_version: 1, admin: { open: false, remaining_seconds: 0 } }), signal);
  }
  if (path === '/api/v1/services' && method === 'GET') {
    const l = m.s.list;
    if (l === 'hang') return new Promise((_, reject) => signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError'))));
    if (l === 'network') return later(null, signal).then(() => Promise.reject(new TypeError('mock: no answer')));
    if (l === 'systemd') return later(apiError(503, 'services_unavailable'), signal);
    if (l === 'unauthorized') {
      m.signedOut = true;
      return later(apiError(401, 'unauthenticated'), signal);
    }
    const next = m.s.first?.shift() ?? l;
    return later(json({ ...next, read_at: new Date().toISOString() }), signal);
  }
  if (path === '/api/v1/services/usage' && method === 'GET') {
    // Invented load for every second unit of the list, so the table has something to show.
    const l = m.s.list;
    const units = (typeof l === 'object' ? l.services : []).map((u, i) => ({ name: u.name, cpu_percent: (i % 5) * 0.4, memory_bytes: (((i * 7) % 23) + 1) * 3_000_000 }));
    return later(json({ schema_version: 1, cpu_percent: 12, memory_used_bytes: 1_200_000_000, memory_total_bytes: 4_000_000_000, memory_estimated: false, units }), signal);
  }
  if (path === '/api/v1/services/action' && method === 'GET') {
    const next = m.actions.length > 1 ? m.actions.shift()! : (m.actions[0] ?? noAction);
    return later(json(next), signal);
  }
  if (path === '/api/v1/power' && method === 'GET') return later(json(powerOf(m.s).state), signal);
  if ((path === '/api/v1/power' || path === '/api/v1/services/action') && method === 'POST' && !m.admin) return later(apiError(403, 'admin_required'), signal);
  if (path === '/api/v1/power' && method === 'POST') {
    const p = powerOf(m.s);
    if (p.state && !p.state.broker_available) return later(apiError(503, 'unavailable'), signal);
    if (p.post === 'accepted') {
      m.health = [...p.health];
      return later(json({ schema_version: 1, accepted: true }), signal);
    }
    if (p.post.status === 401) m.signedOut = true;
    const res = apiError(p.post.status, p.post.code);
    if (p.post.retryAfter === undefined) return later(res, signal);
    return later(json({ error: { code: p.post.code, message: 'mock', recovery: 'mock', correlation_id: 'mock', retry_after_seconds: p.post.retryAfter } }, p.post.status), signal);
  }
  if (path === '/healthz' && method === 'GET') {
    // Before an accepted request the device answers; afterwards the scenario's course.
    const next = m.health === null ? true : m.health.length > 1 ? m.health.shift()! : (m.health[0] ?? true);
    if (!next) return later(null, signal).then(() => Promise.reject(new TypeError('mock: no answer')));
    return later(json({ status: 'ok', version: '0.0.0-mock', pid: 1 }), signal);
  }
  if (path === '/api/v1/services/action' && method === 'POST') {
    const l = m.s.list;
    if (typeof l === 'object' && !l.broker_available) return later(apiError(503, 'unavailable'), signal);
    if (m.actions.length > 1) return later(apiError(409, 'busy'), signal);
    m.actions = m.s.after(String(body.unit), String(body.action));
    return later(json({ schema_version: 1, accepted: true }, 202), signal);
  }
  return null;
}

/** Replaces window.fetch for the session and services routes. Unknown scenario: nothing is replaced. */
// The tabs Protokoll, Prozesse and Änderungen: the same made-up data in every scenario.
function activityAnswer(method: string, path: string): Response | null {
  const json = (body: unknown) => new Response(JSON.stringify(body), { headers: { 'content-type': 'application/json' } });
  if (path === '/api/v1/journal' && method === 'POST') {
    const e = (seconds: number, priority: number, unit: string, message: string, masked = false) => ({ time: Date.now() - seconds * 1000, priority, unit, pid: 612, message, masked });
    return json({
      entries: [
        e(20, 6, 'tailscaled.service', 'magicsock: endpoints changed'),
        e(95, 4, 'kernel', 'hwmon hwmon1: Undervoltage detected!'),
        e(180, 3, 'cron.service', 'job "backup" failed with exit status 1'),
        e(400, 6, 'ssh.service', 'Accepted publickey for admin from 192.0.2.10 port 50022 ssh2'),
        e(900, 5, 'oarfish.service', 'update check finished'),
        e(1300, 6, 'podman.service', 'starting with token=••••••', true),
        e(2400, 6, 'NetworkManager.service', 'connectivity is now full'),
      ],
    });
  }
  if (method !== 'GET') return null;
  if (path === '/api/v1/processes/all') {
    const row = (pid: number, name: string, user: string, kind: string, unit: string, cpu: number, mib: number) => ({ pid, name, user, kind, unit, cpu_percent: cpu, memory_bytes: mib * 1048576 });
    return json({
      schema_version: 1,
      total: 87,
      processes: [
        row(1423, 'python3', 'apps', 'container', '', 4.2, 137),
        row(1502, 'node', 'apps', 'container', '', 1.8, 55),
        row(1101, 'podman', 'root', 'service', 'podman.service', 0.9, 34),
        row(761, 'oarfish', 'oarfish', 'service', 'oarfish.service', 0.6, 31),
        row(612, 'tailscaled', 'root', 'service', 'tailscaled.service', 0.2, 17),
        row(520, 'NetworkManager', 'root', 'service', 'NetworkManager.service', 0.1, 14),
        row(231, 'systemd-journal', 'root', 'service', 'systemd-journald.service', 0.2, 11),
        row(1, 'systemd', 'root', '', '', 0.1, 9),
        row(2291, 'sshd', 'admin', 'session', '', 0, 6),
      ],
    });
  }
  if (path === '/api/v1/metrics') return json(piMetrics); // the names of the power dialog
  if (path === '/api/v1/changes') {
    const c = (minutes: number, action: string, target: string, result = 'success') => ({ time: new Date(Date.now() - minutes * 60000).toISOString(), user: 'admin', action, target, result, count: 1 });
    return json({
      schema_version: 1,
      truncated: false,
      changes: [
        c(12, 'service_restart', 'service/cron.service'),
        c(13, 'admin_opened', 'admin'),
        c(15, 'login_succeeded', 'session'),
        c(1500, 'container_stopped', 'plugin/containers'),
        c(1600, 'login_failed', 'session', 'invalid_credentials'),
        c(4500, 'system_reboot', 'system'),
        c(4520, 'update_started', 'update/0.1.0-alpha.34'),
        c(11000, 'setting_changed', 'settings/hostname'),
      ],
    });
  }
  return null;
}

export function installServicesMock(name: string): boolean {
  const make = scenarios[name];
  if (!make) return false;
  const s = make();
  const m: Mock = { s, signedOut: false, admin: !s.adminClosed, actions: [noAction], health: null };
  const real = window.fetch.bind(window);
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const href = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
    const url = new URL(href, location.href);
    const method = (init?.method ?? (input instanceof Request ? input.method : 'GET')).toUpperCase();
    let body: Record<string, unknown> = {};
    try {
      body = typeof init?.body === 'string' && init.body !== '' ? (JSON.parse(init.body) as Record<string, unknown>) : {};
    } catch {
      body = {};
    }
    if (url.origin === location.origin) {
      const r = activityAnswer(method, url.pathname) ?? (await answer(m, method, url.pathname, body, init?.signal));
      if (r) return r;
    }
    return real(input, init);
  };
  console.info(`[${devMockMarker}] services scenario "${name}"`);
  return true;
}
