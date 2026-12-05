// The update notice (ORB-UPD-001, ADR 0010 A11.1, D-C68, D-C119): asked once
// when the signed-in interface opens, and only while its switch is on. There is
// no timer; the service checks GitHub at most once in 24 hours. A failure of
// any kind is silent. Nothing here throws.
import { handleUnauthorized } from './session';
import { fetchSettings } from './settings';

let available = $state<string | null>(null);
// A later load or the switch makes an answer that is still on its way obsolete.
let turn = 0;

/** The newer version to announce, or null. */
export function noticeVersion(): string | null {
  return available;
}

/** Forgets the notice: the switch is off, or the app is left. */
export function clearUpdateNotice(): void {
  turn++;
  available = null;
}

/** Asks the notice route. The caller has seen that the switch is on. */
export async function askUpdateNotice(fetchFn: typeof fetch = fetch): Promise<void> {
  const mine = ++turn;
  try {
    const res = await fetchFn('/api/v1/update/notice', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(20000) });
    if (await handleUnauthorized(res)) return;
    if (!res.ok) return;
    const body = (await res.json()) as { schema_version?: unknown; available?: { version?: unknown } | null };
    const version = body.schema_version === 1 ? body.available?.version : null;
    if (mine === turn) available = typeof version === 'string' && /^[0-9A-Za-z._+-]{1,64}$/.test(version) ? version : null;
  } catch {
    // silent
  }
}

/** At the opening of the interface: reads the switch first. */
export async function loadUpdateNotice(fetchFn: typeof fetch = fetch): Promise<void> {
  clearUpdateNotice();
  const mine = turn;
  const s = await fetchSettings(fetchFn);
  if (mine === turn && s.ok && s.value.update_notice === 'on') await askUpdateNotice(fetchFn);
}
