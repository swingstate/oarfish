// The names of the connected wireless networks (ORB-NET-002). Read once when
// the network page opens; a name that cannot be read is simply not shown.
import { handleUnauthorized } from './session';

/** Interface name to network name; empty when nothing is known. */
export async function fetchWifiNames(fetchFn: typeof fetch = fetch): Promise<Record<string, string>> {
  try {
    const res = await fetchFn('/api/v1/network/wifi', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(20000) });
    if ((await handleUnauthorized(res)) || !res.ok) return {};
    const body = (await res.json()) as { schema_version?: unknown; networks?: unknown };
    if (body.schema_version !== 1 || !Array.isArray(body.networks)) return {};
    const out: Record<string, string> = {};
    for (const n of body.networks as { interface?: unknown; ssid?: unknown }[]) {
      if (typeof n?.interface === 'string' && typeof n.ssid === 'string') out[n.interface] = n.ssid;
    }
    return out;
  } catch {
    return {};
  }
}
