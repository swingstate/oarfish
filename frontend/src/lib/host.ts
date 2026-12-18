import { handleUnauthorized } from './session';
import { fmt, has, msg, t } from './i18n';

/** One fact of the host inventory (GET /api/v1/host, schema_version 1). */
export interface HostFact {
  ref: string;
  state: string;
  active?: string;
  start_mode?: string;
  install?: string;
  version?: string;
  config?: string;
  family?: string;
  port?: number;
  scope?: string;
  owner?: string;
  interface?: string;
}

export interface HostKind {
  kind: string;
  /** ok, or unknown when a needed source could not be read. */
  status: string;
  facts: HostFact[];
  truncated: boolean;
}

export interface HostInventory {
  schema_version: number;
  kinds: HostKind[];
}

export type HostResult = { ok: true; inventory: HostInventory } | { ok: false };

/** Reads the host inventory from the Oarfish core. Never throws. */
export async function fetchHost(fetchFn: typeof fetch = fetch, timeoutMs = 10000): Promise<HostResult> {
  try {
    const res = await fetchFn('/api/v1/host', {
      cache: 'no-store',
      credentials: 'same-origin',
      signal: AbortSignal.timeout(timeoutMs),
    });
    if (await handleUnauthorized(res)) return { ok: false };
    if (!res.ok) return { ok: false };
    const body: unknown = await res.json();
    if (!isInventory(body)) return { ok: false };
    return { ok: true, inventory: body };
  } catch {
    return { ok: false };
  }
}

function isInventory(v: unknown): v is HostInventory {
  const d = v as Partial<HostInventory> | null;
  return (
    typeof d === 'object' &&
    d !== null &&
    d.schema_version === 1 &&
    Array.isArray(d.kinds) &&
    d.kinds.every(
      (k) => typeof k === 'object' && k !== null && typeof k.kind === 'string' && typeof k.status === 'string' && Array.isArray(k.facts),
    )
  );
}

/** One row of the Host card: a label, a plain value, and an optional list. */
export interface HostRow {
  kind: string;
  label: string;
  /** Null: the kind could not be read. */
  value: string | null;
  items: string[];
  truncated: boolean;
}

/** The order of the rows on the card. unit and package appear only with facts. */
const order = [
  'network_backend',
  'resolver',
  'firewall_backend',
  'route',
  'interface',
  'listener',
  'kernel_feature',
  'container_engine',
  'manager',
  'unit',
  'package',
];

const name = (prefix: string, ref: string) => (has(prefix + ref) ? msg(prefix + ref) : ref);

/** A unit-based fact in plain words: its name and whether it runs. */
function withState(prefix: string, f: HostFact): string {
  return fmt('hostNamed', { name: name(prefix, f.ref), state: msg(f.state === 'active' ? 'hostState.active' : 'hostState.inactive') });
}

function listener(f: HostFact): string {
  return fmt('hostPort', {
    port: String(f.port ?? ''),
    protocol: f.family?.startsWith('udp') ? 'UDP' : 'TCP',
    scope: name('hostScope.', f.scope ?? ''),
    owner: name('hostOwner.', f.owner ?? ''),
  });
}

/** The rows of the Host card, in plain words. */
export function hostRows(inv: HostInventory): HostRow[] {
  const rows: HostRow[] = [];
  for (const kind of order) {
    const k = inv.kinds.find((x) => x.kind === kind);
    if (!k) continue;
    const label = msg('hostField.' + kind);
    if (k.status !== 'ok') {
      rows.push({ kind, label, value: null, items: [], truncated: false });
      continue;
    }
    const present = k.facts.filter((f) => f.state !== 'absent' && f.state !== 'not_installed' && f.state !== 'not_loaded');
    let value: string;
    let items: string[] = [];
    switch (kind) {
      case 'network_backend':
      case 'firewall_backend':
      case 'manager': {
        const prefix = kind === 'network_backend' ? 'hostBackend.' : kind === 'firewall_backend' ? 'hostFirewall.' : 'hostManager.';
        value = present.length === 0 ? t.hostNone : present.map((f) => withState(prefix, f)).join(', ');
        break;
      }
      case 'resolver':
        value = k.facts.length === 0 ? t.hostNone : name('hostResolver.', k.facts[0].state);
        break;
      case 'route': {
        const parts = k.facts.map((f) =>
          f.state === 'present'
            ? fmt('hostRouteVia', { family: f.ref === 'default_ipv6' ? 'IPv6' : 'IPv4', iface: f.interface ?? '' })
            : fmt(f.state === 'unknown' ? 'hostRouteUnknown' : 'hostRouteNone', { family: f.ref === 'default_ipv6' ? 'IPv6' : 'IPv4' }),
        );
        value = parts.length === 0 ? t.hostNone : parts.join(', ');
        break;
      }
      case 'interface':
        value = present.length === 0 ? t.hostNone : present.map((f) => fmt('hostIface', { name: f.ref, kind: name('hostIf.', f.state) })).join(', ');
        break;
      case 'listener':
        value = present.length === 0 ? t.hostNone : fmt('hostPortsCount', { count: present.length });
        items = present.map(listener);
        break;
      case 'kernel_feature':
        // tun also says when the module is only loadable, and no feature reads
        // as present when it could not be checked.
        value =
          present.length === 0
            ? t.hostNone
            : present
                .map((f) =>
                  f.state === 'present' ? name('hostFeature.', f.ref) : fmt('hostNamed', { name: name('hostFeature.', f.ref), state: msg('hostState.' + f.state) }),
                )
                .join(', ');
        break;
      default:
        // container_engine, unit, package: refs of the software table.
        if (k.facts.length === 0 && (kind === 'unit' || kind === 'package')) continue;
        value = present.length === 0 ? t.hostNone : present.map((f) => f.ref).join(', ');
    }
    rows.push({ kind, label, value, items, truncated: k.truncated });
  }
  return rows;
}
