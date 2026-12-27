// The changes made through Oarfish (GET /api/v1/changes, schema_version 1),
// read from the audit file. Never throws.
import { handleUnauthorized } from './session';

export interface Change {
  time: string;
  /** The account, or "-" for a request without a session. */
  user: string;
  action: string;
  target: string;
  result: string;
  count: number;
}

export interface Changes {
  schema_version: 1;
  /** There are older entries than the ones answered. */
  truncated: boolean;
  changes: Change[];
}

export const changeKinds = ['all', 'login', 'apps', 'system'] as const;
export type ChangeKind = (typeof changeKinds)[number];

export function kindOf(action: string): Exclude<ChangeKind, 'all'> {
  if (/^(setup_|login_|logout|password_|profile_|session_|mfa_|admin_|account_|ssh_key_)/.test(action)) return 'login';
  if (/^(service_|plugin_|container_|engine_|registry_|tailscale_|host_use_)/.test(action)) return 'apps';
  return 'system';
}

function isChange(v: unknown): v is Change {
  const c = v as Partial<Change> | null;
  return (
    typeof c === 'object' &&
    c !== null &&
    [c.time, c.user, c.action, c.target, c.result].every((x) => typeof x === 'string') &&
    typeof c.count === 'number'
  );
}

/** The entries, or null when they cannot be had. */
export async function fetchChanges(fetchFn: typeof fetch = fetch, timeoutMs = 20000): Promise<Changes | null> {
  try {
    const res = await fetchFn('/api/v1/changes', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(timeoutMs) });
    if ((await handleUnauthorized(res)) || !res.ok) return null;
    const body = (await res.json()) as Partial<Changes> | null;
    if (body?.schema_version !== 1 || typeof body.truncated !== 'boolean' || !Array.isArray(body.changes) || !body.changes.every(isChange)) return null;
    return body as Changes;
  } catch {
    return null;
  }
}
