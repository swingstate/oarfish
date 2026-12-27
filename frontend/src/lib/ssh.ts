// SSH access on the page Netzwerk (ADR 0028 W7). The password is sent once and
// not kept here.
import { waitText } from './authErrors';
import { has, msg, t } from './i18n';
import { handleUnauthorized, postJSON } from './session';

export interface SshState {
  installed: boolean;
  running: boolean;
  /** Starts with the hardware. */
  boot: boolean;
  /** Password sign-in as the SSH server says it. */
  password: 'on' | 'off' | 'unknown';
  /** The linked user has an SSH key. */
  key: boolean;
  installing: boolean;
  /** How the last installation ended, when it failed. */
  failed: string;
}

export type SshChange =
  | { action: 'state' }
  | { action: 'install'; password_login: 'on' | 'off'; password: string }
  | { action: 'enable'; password: string }
  | { action: 'disable' }
  | { action: 'password_login'; password_login: 'on' | 'off'; password: string };

export type SshReply = { ok: true; value: SshState } | { ok: false; code: string; retryAfter: number | null };

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);

function state(v: unknown): SshState | null {
  if (!isObj(v) || (v.password !== 'on' && v.password !== 'off' && v.password !== 'unknown')) return null;
  return {
    installed: v.installed === true,
    running: v.running === true,
    boot: v.boot === true,
    password: v.password,
    key: v.key === true,
    installing: v.installing === true,
    failed: typeof v.failed === 'string' ? v.failed : '',
  };
}

/** Why the hardware offers nothing, '' when it does, null when unknown. */
export async function sshReason(fetchFn: typeof fetch = fetch): Promise<string | null> {
  try {
    const res = await fetchFn('/api/v1/network/ssh', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(20000) });
    if ((await handleUnauthorized(res)) || !res.ok) return null;
    const b = (await res.json()) as unknown;
    return isObj(b) && typeof b.reason === 'string' ? b.reason : null;
  } catch {
    return null;
  }
}

/** Reads or changes SSH access; the answer is the state after it. */
export async function ssh(c: SshChange): Promise<SshReply> {
  const r = await postJSON('/api/v1/network/ssh', c, fetch, 40000);
  if (!r.ok) return { ok: false, code: r.code, retryAfter: r.retryAfter };
  const value = isObj(r.body) ? state(r.body.ssh) : null;
  return value === null ? { ok: false, code: 'shape', retryAfter: null } : { ok: true, value };
}

export function sshErrorText(code: string, retryAfter: number | null = null): string {
  if (code === 'rate_limited') return waitText(retryAfter);
  if (code === 'network') return t.errorNetwork;
  const key = `sshErr.${code}`;
  return has(key) ? msg(key) : t.errorGeneric;
}
