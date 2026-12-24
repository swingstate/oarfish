// Network shares (ADR 0020): the list, and the changes of it. The password is
// sent once and never comes back.
import { waitText } from './authErrors';
import { startChange, fetchOperation } from './drives';
import { has, msg, t } from './i18n';
import { handleUnauthorized, postJSON } from './session';

export type ShareKind = 'smb' | 'nfs';

export interface Share {
  id: string;
  name: string;
  kind: ShareKind;
  host: string;
  share: string;
  user?: string;
  mounted?: boolean;
  reachable: boolean;
}

export interface NewShare {
  name: string;
  kind: ShareKind;
  host: string;
  share: string;
  user: string;
  password: string;
}

export function shareErrorText(code: string, retryAfter: number | null = null): string {
  if (code === 'rate_limited') return waitText(retryAfter);
  if (code === 'network') return t.errorNetwork;
  const key = `sharesErr.${code}`;
  return has(key) ? msg(key) : t.errorGeneric;
}

const isShare = (v: unknown): v is Share => {
  const s = v as Share;
  return !!s && typeof s.id === 'string' && typeof s.name === 'string' && (s.kind === 'smb' || s.kind === 'nfs') && typeof s.host === 'string' && typeof s.share === 'string' && typeof s.reachable === 'boolean';
};

export async function fetchShares(fetchFn: typeof fetch = fetch): Promise<Share[] | null> {
  try {
    const r = await fetchFn('/api/v1/shares', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(15000) });
    if (await handleUnauthorized(r)) return null;
    if (!r.ok) return null;
    const body = (await r.json()) as { shares?: unknown };
    return Array.isArray(body.shares) && body.shares.every(isShare) ? body.shares : null;
  } catch {
    return null;
  }
}

export type ShareChange = ({ action: 'add' } & NewShare) | { action: 'remove' | 'mount' | 'unmount'; id: string };

export async function changeShare(c: ShareChange, fetchFn: typeof fetch = fetch): Promise<{ ok: true } | { ok: false; code: string; retryAfter: number | null }> {
  const r = await postJSON('/api/v1/shares/action', c, fetchFn, 60000);
  return r.ok ? { ok: true } : { ok: false, code: r.code, retryAfter: r.retryAfter };
}

/** Installs the program a kind of share needs and waits for the end. */
export async function installShareTool(kind: ShareKind, wait = 2000): Promise<boolean> {
  const started = await startChange({ action: 'tool_install', tool: kind });
  if (!started.ok) return false;
  for (let i = 0; i < 300; i++) {
    await new Promise((done) => setTimeout(done, wait));
    const o = await fetchOperation(started.value);
    if (!o.ok) return false;
    if (o.value.done) return o.value.result === 'success';
  }
  return false;
}
