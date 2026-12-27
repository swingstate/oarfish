// The card "Fernzugriff" of the page Netzwerk (contract 11.1, D-C132): the
// state of each plugin that provides network.connectivity, from
// GET /api/v1/plugins/connectivity. The page asks once when it opens; there
// is no timer. Everything that arrives is checked; names, addresses and the
// network's name are data and shown as text.
import { handleUnauthorized } from './session';
import type { Tone } from './ui';

export const remoteStates = ['not_installed', 'stopped', 'needs_login', 'connecting', 'connected', 'error'] as const;
export type RemoteState = (typeof remoteStates)[number];

export interface RemoteProvider {
  id: string;
  /** ok, or unavailable when the provider gave no answer. */
  read: 'ok' | 'unavailable';
  state?: RemoteState;
  object_state?: string;
  addresses: string[];
  interface?: string;
  network?: string;
  stale: boolean;
}

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const optString = (v: unknown) => v === undefined || typeof v === 'string';

function isProvider(v: unknown): v is RemoteProvider {
  return (
    isObj(v) &&
    typeof v.id === 'string' &&
    (v.read === 'ok' || v.read === 'unavailable') &&
    (v.state === undefined || (remoteStates as readonly unknown[]).includes(v.state)) &&
    optString(v.object_state) &&
    optString(v.interface) &&
    optString(v.network) &&
    Array.isArray(v.addresses) &&
    v.addresses.length <= 4 &&
    v.addresses.every((a) => typeof a === 'string') &&
    typeof v.stale === 'boolean'
  );
}

/** The providers, or null when the list could not be read (no plugin system, offline, a wrong shape). */
export async function fetchConnectivity(fetchFn: typeof fetch = fetch): Promise<RemoteProvider[] | null> {
  try {
    const res = await fetchFn('/api/v1/plugins/connectivity', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(15000) });
    if (await handleUnauthorized(res)) return null;
    if (!res.ok) return null;
    const b = (await res.json()) as unknown;
    if (!isObj(b) || b.schema_version !== 1 || !Array.isArray(b.providers) || !b.providers.every(isProvider)) return null;
    return b.providers;
  } catch {
    return null;
  }
}

/** The provider's software is there, but Oarfish did not set it up and nobody confirmed its use: not a fault. */
const isForeign = (p: RemoteProvider) => p.read === 'ok' && p.state === 'error' && p.object_state === 'foreign';

/** The word of a provider's state; an unread one is "Nicht lesbar". */
export function remoteStateKey(p: RemoteProvider): `remoteState.${RemoteState | 'foreign' | 'unreadable'}` {
  if (isForeign(p)) return 'remoteState.foreign';
  return p.read === 'ok' && p.state ? `remoteState.${p.state}` : 'remoteState.unreadable';
}

export function remoteTone(p: RemoteProvider): Tone {
  if (p.read !== 'ok') return 'warning';
  if (isForeign(p)) return 'information';
  switch (p.state) {
    case 'connected':
      return 'success';
    case 'connecting':
      return 'information';
    case 'needs_login':
      return 'warning';
    case 'error':
      return 'critical';
    default:
      return 'neutral';
  }
}

/** The address the card shows: the first IPv4 address, else the first one (D-C132, IPv4 first). */
export function remoteAddress(p: RemoteProvider): string | null {
  return p.addresses.find((a) => !a.includes(':')) ?? p.addresses[0] ?? null;
}

/** The address of the tab of a plugin's section on the page Netzwerk (D-C156). */
export const sectionHref = (id: string) => `#/network/${id}`;

/** The plugin id of the address of such a tab, #/network/<id>, or null. */
export function parseSectionHash(hash: string): string | null {
  const m = /^#\/network\/([a-z][a-z0-9]{1,23})$/.exec(hash);
  // "settings" is the area of the page itself (lib/networkArea.ts).
  return m && m[1] !== 'settings' ? m[1]! : null;
}
