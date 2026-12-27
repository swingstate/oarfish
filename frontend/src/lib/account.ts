// The account page: GET /api/v1/account and the two changes on it.
import { adoptProfile } from './profile.svelte';
import { handleUnauthorized, postJSON } from './session';

export interface AccountSession {
  id: string;
  current: boolean;
  client: string;
  via: 'local' | 'lan' | 'tailnet' | '';
  created_at: string;
  last_seen_at: string;
}

export interface AccountActivity {
  time: string;
  action: string;
  result: string;
  count: number;
}

export interface Account {
  schema_version: number;
  username: string;
  display_name: string;
  start_folder: string;
  /** How long the administration mode lasts, in minutes, and whether it can be chosen. */
  admin_minutes: number;
  admin_choice: boolean;
  created_at: string;
  sessions: AccountSession[];
  activity: AccountActivity[];
}

function adopt(body: unknown): Account | null {
  const a = body as Account | null;
  if (typeof a !== 'object' || a === null || a.schema_version !== 1 || !Array.isArray(a.sessions) || !Array.isArray(a.activity)) return null;
  adoptProfile(a.display_name, a.start_folder);
  return a;
}

export async function fetchAccount(fetchFn: typeof fetch = fetch): Promise<Account | null> {
  try {
    const res = await fetchFn('/api/v1/account', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(20000) });
    if ((await handleUnauthorized(res)) || !res.ok) return null;
    return adopt(await res.json());
  } catch {
    return null;
  }
}

async function change(url: string, body: unknown): Promise<Account | null> {
  const r = await postJSON(url, body);
  return r.ok ? adopt(r.body) : null;
}

export const saveProfile = (body: { display_name?: string; start_folder?: string; admin_minutes?: number }): Promise<Account | null> => change('/api/v1/account/profile', body);
export const endSessions = (body: { id: string } | { others: true }): Promise<Account | null> => change('/api/v1/account/sessions', body);
