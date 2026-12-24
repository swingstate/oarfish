// The user of the hardware that the administrator is linked with, and the SSH
// keys of that user (ADR 0021). Names and keys come from the hardware and are
// text, never markup. The password is sent once and not kept here.
import { waitText } from './authErrors';
import { has, msg, t } from './i18n';
import { handleUnauthorized, postJSON, type SendResult } from './session';

/** reason is '' while the root side has the operations; name is '' without a link. */
export interface UserLink {
  reason: string;
  name: string;
  /** Oarfish made this user. */
  made: boolean;
}

export interface SshKey {
  kind: string;
  fingerprint: string;
  comment: string;
  options?: boolean;
  added?: boolean;
}

export interface SshKeys {
  /** A new key needs the password: this user can become root. */
  password: boolean;
  keys: SshKey[];
  revision: string;
  other: boolean;
  ssh: { standard: boolean; password: boolean; limited: boolean; running: boolean };
}

export type Reply<T> = { ok: true; value: T } | { ok: false; code: string; retryAfter: number | null };

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const shape = { ok: false, code: 'shape', retryAfter: null } as const;

let link = $state<UserLink | null>(null);

/** The link as last read, or null. */
export const userLink = (): UserLink | null => link;
export function forgetUserLink(): void {
  link = null;
}

export async function loadUserLink(fetchFn: typeof fetch = fetch): Promise<UserLink | null> {
  try {
    const res = await fetchFn('/api/v1/account/user', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(20000) });
    if ((await handleUnauthorized(res)) || !res.ok) return null;
    const b = (await res.json()) as unknown;
    if (!isObj(b) || typeof b.reason !== 'string' || typeof b.name !== 'string' || typeof b.made !== 'boolean') return null;
    link = { reason: b.reason, name: b.name, made: b.made };
    return link;
  } catch {
    return null;
  }
}

function read<T>(r: SendResult, take: (b: Record<string, unknown>) => T | null): Reply<T> {
  if (!r.ok) return { ok: false, code: r.code, retryAfter: r.retryAfter };
  const value = isObj(r.body) ? take(r.body) : null;
  return value === null ? shape : { ok: true, value };
}

const strings = (v: unknown): string[] | null => (v === undefined ? [] : Array.isArray(v) && v.every((s) => typeof s === 'string') ? v : null);

/** The users of the choice, and the name of a new user whose making was cut short. */
export async function fetchUsers(): Promise<Reply<{ users: string[]; unfinished: string }>> {
  return read(await postJSON('/api/v1/account/user', { action: 'users' }, fetch, 40000), (b) => {
    const users = strings(b.users);
    return users && { users, unfinished: typeof b.name === 'string' ? b.name : '' };
  });
}

export async function setUser(action: 'link' | 'create', name: string): Promise<Reply<true>> {
  const r = read(await postJSON('/api/v1/account/user', { action, name }, fetch, 40000), (b) => (b.name === name ? (true as const) : null));
  if (r.ok) link = { reason: '', name, made: action === 'create' };
  return r;
}

export async function unlinkUser(): Promise<Reply<true>> {
  const sent = await postJSON('/api/v1/account/user', { action: 'unlink' }, fetch, 40000);
  // Unlinked in another window: the same end.
  const r: Reply<true> = !sent.ok && sent.code === 'already_in_state' ? { ok: true, value: true } : read(sent, () => true as const);
  if (r.ok) link = { reason: '', name: '', made: false };
  return r;
}

const isKey = (v: unknown): v is SshKey => isObj(v) && typeof v.kind === 'string' && typeof v.fingerprint === 'string' && typeof v.comment === 'string';

export type KeyChange = { action: 'list' } | { action: 'add'; key: string; password: string } | { action: 'remove'; fingerprint: string; revision: string };

/** Reads or changes the keys; the answer is always the list as it is now. */
export async function sshKeys(c: KeyChange): Promise<Reply<SshKeys>> {
  return read(await postJSON('/api/v1/account/keys', c, fetch, 40000), (b) => {
    const keys = b.keys === undefined ? [] : b.keys;
    const s = b.ssh;
    if (!Array.isArray(keys) || !keys.every(isKey) || typeof b.revision !== 'string' || !isObj(s)) return null;
    return {
      password: b.password === true,
      keys,
      revision: b.revision,
      other: b.other === true,
      ssh: { standard: s.standard === true, password: s.password === true, limited: s.limited === true, running: s.running === true },
    };
  });
}

export function userErrorText(code: string, retryAfter: number | null = null): string {
  if (code === 'rate_limited') return waitText(retryAfter);
  if (code === 'network') return t.errorNetwork;
  const key = `huErr.${code}`;
  return has(key) ? msg(key) : t.errorGeneric;
}

/** What a pasted text is, before anything is sent. */
export type PastedKey = { state: 'empty' | 'private' | 'invalid' } | { state: 'public'; line: string; kind: string; comment: string };

const publicKey = /^(ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp(?:256|384|521)|sk-ssh-ed25519@openssh\.com|sk-ecdsa-sha2-nistp256@openssh\.com) ([A-Za-z0-9+/]+={0,2})(?: +(.*))?$/;

export function pastedKey(text: string): PastedKey {
  const line = text.trim();
  if (line === '') return { state: 'empty' };
  if (/PRIVATE KEY|PuTTY-User-Key-File/i.test(line)) return { state: 'private' };
  const m = publicKey.exec(line);
  return m ? { state: 'public', line, kind: m[1]!, comment: m[3] ?? '' } : { state: 'invalid' };
}

/** The fingerprint as ssh-keygen shows it, or null where the browser cannot compute it. */
export async function fingerprintOf(line: string): Promise<string | null> {
  try {
    const raw = Uint8Array.from(atob(line.split(/ +/)[1] ?? ''), (c) => c.charCodeAt(0));
    const hash = new Uint8Array(await crypto.subtle.digest('SHA-256', raw));
    return 'SHA256:' + btoa(String.fromCharCode(...hash)).replace(/=+$/, '');
  } catch {
    return null;
  }
}

/** The own folder of the linked user, as a place of the file manager. */
export const ownPlace = (): { root: string; path: string } | null => (link && link.name !== '' ? { root: 'home', path: link.name } : null);
