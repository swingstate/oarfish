// DNS servers on the page Netzwerk (ADR 0028 W3). The hardware takes a change
// back by itself unless it is confirmed; the page only shows the time.
import { waitText } from './authErrors';
import { has, msg, t } from './i18n';
import { handleUnauthorized, postJSON } from './session';

export interface DnsLink {
  name: string;
  wifi: boolean;
  /** The servers were chosen here. */
  own: boolean;
  dns: string[];
}

export interface DnsPending {
  interface: string;
  servers: string[];
  remaining_seconds: number;
}

export interface DnsState {
  /** Why nothing is offered, '' when something is. */
  reason: string;
  backend: string;
  links: DnsLink[];
  pending: DnsPending | null;
  /** A change was not confirmed in time and has been taken back. */
  expired: boolean;
}

export type DnsChange = { action: 'dns'; interface: string; servers: string[] } | { action: 'confirm' } | { action: 'revert' };

export type DnsReply = { ok: true } | { ok: false; code: string; retryAfter: number | null };

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const texts = (v: unknown): string[] => (Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []);

export async function fetchDns(fetchFn: typeof fetch = fetch): Promise<DnsState | null> {
  try {
    const res = await fetchFn('/api/v1/network/config', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(20000) });
    if ((await handleUnauthorized(res)) || !res.ok) return null;
    const b = (await res.json()) as unknown;
    if (!isObj(b) || typeof b.reason !== 'string') return null;
    const n = isObj(b.network) ? b.network : {};
    const p = isObj(n.pending) ? n.pending : null;
    return {
      reason: b.reason,
      backend: typeof n.backend === 'string' ? n.backend : '',
      links: (Array.isArray(n.links) ? n.links : []).filter(isObj).map((l) => ({ name: String(l.name), wifi: l.wifi === true, own: l.own === true, dns: texts(l.dns) })),
      pending: p ? { interface: String(p.interface), servers: texts(p.servers), remaining_seconds: Number(p.remaining_seconds) || 0 } : null,
      expired: n.expired === true,
    };
  } catch {
    return null;
  }
}

export async function changeDns(c: DnsChange): Promise<DnsReply> {
  const r = await postJSON('/api/v1/network/config', c, fetch, 40000);
  return r.ok ? { ok: true } : { ok: false, code: r.code, retryAfter: r.retryAfter };
}

/** The addresses of an input, separated by commas or spaces. */
export function splitServers(text: string): string[] {
  return text.split(/[\s,;]+/).filter((s) => s !== '');
}

export function dnsErrorText(code: string, retryAfter: number | null = null): string {
  if (code === 'rate_limited') return waitText(retryAfter);
  if (code === 'network') return t.errorNetwork;
  if (code === 'invalid_request') return t.dnsBadAddress;
  const key = `dnsErr.${code}`;
  return has(key) ? msg(key) : t.errorGeneric;
}
