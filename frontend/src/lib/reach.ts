// Where the page was opened from decides which sentences are true (ADR 0012 N7
// item 5, docs/UI.md "Text rules"): the sentences about an SSH tunnel and
// "loopback only" belong to a page opened over loopback; a page opened from the
// local network names the address it was reached at. The addresses that work
// now come from /healthz on loopback (the `lan` member, ADR 0012 N9).
import { fmt, t } from './i18n';

const LAN_SCHEME = 'https:';
const LAN_PORT = '8484';

/** Whether a host name or literal address (with or without brackets) is loopback. */
export function isLoopbackHost(host: string): boolean {
  const h = host.replace(/^\[|\]$/g, '').toLowerCase();
  return h === 'localhost' || h === '::1' || /^127\.\d{1,3}\.\d{1,3}\.\d{1,3}$/.test(h);
}

/** Whether this page was opened over the loopback listener (or a tunnel to it). */
export function overLoopback(): boolean {
  return isLoopbackHost(location.hostname);
}

/** The LAN addresses with an open listener, as links the person can type. Empty when LAN is off or unknown. */
export async function lanAddresses(): Promise<string[]> {
  try {
    const res = await fetch('/healthz', { headers: { Accept: 'application/json' }, cache: 'no-store' });
    if (!res.ok) return [];
    const body = (await res.json()) as { lan?: { addresses?: unknown } };
    const list = body.lan?.addresses;
    if (!Array.isArray(list)) return [];
    return list
      .filter((a): a is string => typeof a === 'string' && /^[0-9a-fA-F:.]{2,45}$/.test(a))
      .map((a) => `${LAN_SCHEME}//${a.includes(':') ? `[${a}]` : a}:${LAN_PORT}`);
  } catch {
    return [];
  }
}

/** The sentence "how Oarfish is reachable" for the page that is open now. */
export function reachText(lan: readonly string[]): string {
  if (!overLoopback()) return fmt('setupBindingOnLan', { address: location.host });
  return lan.length > 0 ? fmt('setupBindingLan', { addresses: lan.join(', ') }) : t.setupBinding;
}
