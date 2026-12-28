// Network settings on the page Netzwerk (ADR 0028 W3, W5): DNS servers, the
// IPv4 address, further Wi-Fi networks and "Wi-Fi off with cable". The hardware
// takes a change back by itself unless it is confirmed; the page only shows the
// time. A Wi-Fi password is sent once and not kept here.
import { waitText } from './authErrors';
import { has, msg, t } from './i18n';
import { handleUnauthorized, postJSON } from './session';

export interface NetLink {
  name: string;
  wifi: boolean;
  /** The DNS servers were chosen here. */
  own: boolean;
  dns: string[];
  /** IPv4 address with its prefix, '' without one. */
  address: string;
  router: string;
  /** The address was chosen here. */
  fixed: boolean;
  /** The address is fixed by something else. */
  locked: boolean;
}

export interface NetPending {
  kind: 'dns' | 'ipv4' | 'cable';
  interface: string;
  address: string;
  remaining_seconds: number;
}

export interface NetState {
  /** Why nothing is offered, '' when something is. */
  reason: string;
  backend: string;
  links: NetLink[];
  wifi: { id: string; name: string }[];
  hasWifi: boolean;
  cableReady: boolean;
  cableOnly: boolean;
  pending: NetPending | null;
  /** A change was not confirmed in time and has been taken back. */
  expired: boolean;
}

export type NetChange =
  | { action: 'dns'; interface: string; servers: string[] }
  | { action: 'ipv4'; interface: string; address: string; router: string; servers: string[] }
  | { action: 'cable_only'; on: boolean }
  | { action: 'wifi_add'; name: string; password: string }
  | { action: 'wifi_forget'; id: string }
  | { action: 'confirm' }
  | { action: 'revert' };

export type NetReply = { ok: true } | { ok: false; code: string; retryAfter: number | null };

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const texts = (v: unknown): string[] => (Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []);

const text = (v: unknown): string => (typeof v === 'string' ? v : '');
const objects = (v: unknown): Record<string, unknown>[] => (Array.isArray(v) ? v.filter(isObj) : []);

export async function fetchNetwork(fetchFn: typeof fetch = fetch): Promise<NetState | null> {
  try {
    const res = await fetchFn('/api/v1/network/config', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(20000) });
    if ((await handleUnauthorized(res)) || !res.ok) return null;
    const b = (await res.json()) as unknown;
    if (!isObj(b) || typeof b.reason !== 'string') return null;
    const n = isObj(b.network) ? b.network : {};
    const p = isObj(n.pending) ? n.pending : null;
    return {
      reason: b.reason,
      backend: text(n.backend),
      links: objects(n.links).map((l) => ({
        name: text(l.name),
        wifi: l.wifi === true,
        own: l.own === true,
        dns: texts(l.dns),
        address: text(l.address),
        router: text(l.router),
        fixed: l.fixed === true,
        locked: l.locked === true,
      })),
      wifi: objects(n.wifi).map((w) => ({ id: text(w.id), name: text(w.name) })),
      hasWifi: n.has_wifi === true,
      cableReady: n.cable_ready === true,
      cableOnly: n.cable_only === true,
      pending: p
        ? {
            kind: p.kind === 'ipv4' || p.kind === 'cable' ? p.kind : 'dns',
            interface: text(p.interface),
            address: text(p.address),
            remaining_seconds: Number(p.remaining_seconds) || 0,
          }
        : null,
      expired: n.expired === true,
    };
  } catch {
    return null;
  }
}

export async function changeNetwork(c: NetChange): Promise<NetReply> {
  const r = await postJSON('/api/v1/network/config', c, fetch, 40000);
  return r.ok ? { ok: true } : { ok: false, code: r.code, retryAfter: r.retryAfter };
}

export interface NetTest {
  /** The name that was looked up. */
  name: string;
  servers: { address: string; ok: boolean; ms: number }[];
  resolve: boolean;
  internet: boolean;
}

/** Tests the DNS servers, a name lookup and the way out. null: no answer. */
export async function testNetwork(): Promise<NetTest | null> {
  const r = await postJSON('/api/v1/network/test', {}, fetch, 30000);
  if (!r.ok || !isObj(r.body) || !isObj(r.body.resolve) || !isObj(r.body.internet)) return null;
  return {
    name: text(r.body.name),
    servers: objects(r.body.servers).map((s) => ({ address: text(s.address), ok: s.ok === true, ms: Number(s.ms) || 0 })),
    resolve: r.body.resolve.ok === true,
    internet: r.body.internet.ok === true,
  };
}

/** A private IPv4 address. */
export function isPrivateIPv4(s: string): boolean {
  const p = s.split('.');
  if (p.length !== 4 || !p.every((x) => /^(0|[1-9]\d{0,2})$/.test(x) && Number(x) <= 255)) return false;
  return p[0] === '10' || (p[0] === '172' && Number(p[1]) >= 16 && Number(p[1]) <= 31) || (p[0] === '192' && p[1] === '168');
}

/** The addresses of an input, separated by commas or spaces. */
export function splitServers(text: string): string[] {
  return text.split(/[\s,;]+/).filter((s) => s !== '');
}

export function netErrorText(code: string, retryAfter: number | null = null): string {
  if (code === 'rate_limited') return waitText(retryAfter);
  if (code === 'network') return t.errorNetwork;
  if (code === 'invalid_request') return t.ncBadInput;
  const key = `dnsErr.${code}`;
  return has(key) ? msg(key) : t.errorGeneric;
}
