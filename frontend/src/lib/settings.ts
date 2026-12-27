// Client for the settings routes (ADR 0012 N8 and A5; docs/UI.md, "Settings
// page") and GET /api/v1/about. Every answer is checked at run time: a shape
// this version does not expect is a load error, never a half-shown page.
// Nothing here throws.
import { handleUnauthorized, postJSON, request } from './session';

const LAN_SCHEME = 'https:';

export const changeKinds = ['lan_on', 'lan_off', 'certificate', 'tailnet_on', 'hostname'] as const;
export type ChangeKind = (typeof changeKinds)[number];
/** A notice may also say that a new device name could not be taken back (ADR 0012 A7 H-2). */
export const noticeKinds = [...changeKinds, 'hostname_kept'] as const;
export type NoticeKind = (typeof noticeKinds)[number];

export interface SettingsView {
  schema_version: 1;
  lan: 'on' | 'off';
  /** This request arrived over a LAN listener. */
  from_lan: boolean;
  lan_off_available: boolean;
  pending: { kind: ChangeKind; remaining_seconds: number; window_seconds: number } | null;
  notice: { kind: NoticeKind; at: string } | null;
  /** Addresses with an open listener; empty while LAN access is off. */
  addresses: string[];
  /** 64 lower-case hex digits, or empty. */
  cert_sha256: string;
  key_sha256: string;
  update_notice: 'on' | 'off';
  /** The own certificate authority (ADR 0012 A9); missing where the service has none. */
  own_ca?: 'on' | 'off';
  ca_sha256?: string;
  /** Access through the tailnet (ADR 0012 A6); null or missing where the service has none. */
  tailnet?: TailnetView | null;
  /** The device name and whether it can be changed here (ADR 0012 A7); null or missing where the service has none. */
  hostname?: HostnameView | null;
}

export const hostnameReasons = ['broker_unavailable', 'needs_component_set', 'not_supported'] as const;
export type HostnameReason = (typeof hostnameReasons)[number];

export interface HostnameView {
  name: string;
  /** Why the name cannot be changed here; empty when it can. */
  reason: '' | HostnameReason;
  /** A responder for <name>.local runs on the device. */
  local: boolean;
  /** A Tailscale daemon runs: the name in the tailnet follows. */
  tailscale: boolean;
}

export const tailnetReasons = ['broker_unavailable', 'needs_component_set', 'plugin_inactive', 'not_managed', 'not_connected'] as const;
export type TailnetReason = (typeof tailnetReasons)[number];

export interface TailnetView {
  state: 'on' | 'off';
  /** Why it cannot be switched on now; empty when it can. */
  reason: '' | TailnetReason;
  /** Tailnet addresses with an open listener; empty while off. */
  addresses: string[];
  /** This request came over the tailnet: off is not offered then. */
  from_tailnet: boolean;
  off_available: boolean;
}

export interface About {
  schema_version: 1;
  version: string;
  commit: string;
  build_date: string;
  architecture: string;
  board_profile: string;
  release_keys: string[];
}

const isKind = (k: unknown): boolean => (changeKinds as readonly unknown[]).includes(k);
const isNoticeKind = (k: unknown): boolean => (noticeKinds as readonly unknown[]).includes(k);
const onOff = (v: unknown): boolean => v === 'on' || v === 'off';
const fingerprint = (v: unknown): boolean => typeof v === 'string' && /^([0-9a-f]{64})?$/.test(v);
const address = (a: unknown): boolean => typeof a === 'string' && /^[0-9a-fA-F:.]{2,45}$/.test(a);

function isTailnetView(v: unknown): boolean {
  if (v === undefined || v === null) return true;
  const n = v as Partial<TailnetView>;
  return (
    typeof n === 'object' &&
    onOff(n.state) &&
    (n.reason === '' || (tailnetReasons as readonly unknown[]).includes(n.reason)) &&
    Array.isArray(n.addresses) &&
    n.addresses.length <= 4 &&
    n.addresses.every(address) &&
    typeof n.from_tailnet === 'boolean' &&
    typeof n.off_available === 'boolean'
  );
}

function isHostnameView(v: unknown): boolean {
  if (v === undefined || v === null) return true;
  const n = v as Partial<HostnameView>;
  return (
    typeof n === 'object' &&
    typeof n.name === 'string' &&
    n.name.length <= 255 &&
    (n.reason === '' || (hostnameReasons as readonly unknown[]).includes(n.reason)) &&
    typeof n.local === 'boolean' &&
    typeof n.tailscale === 'boolean'
  );
}

export function isSettingsView(v: unknown): v is SettingsView {
  const s = v as Partial<SettingsView> | null;
  return (
    typeof s === 'object' &&
    s !== null &&
    s.schema_version === 1 &&
    onOff(s.lan) &&
    onOff(s.update_notice) &&
    typeof s.from_lan === 'boolean' &&
    typeof s.lan_off_available === 'boolean' &&
    (s.pending === null || (typeof s.pending === 'object' && isKind(s.pending.kind) && Number.isInteger(s.pending.remaining_seconds))) &&
    (s.notice === null || (typeof s.notice === 'object' && isNoticeKind(s.notice.kind) && typeof s.notice.at === 'string')) &&
    Array.isArray(s.addresses) &&
    s.addresses.every(address) &&
    fingerprint(s.cert_sha256) &&
    fingerprint(s.key_sha256) &&
    (s.own_ca === undefined || onOff(s.own_ca)) &&
    (s.ca_sha256 === undefined || fingerprint(s.ca_sha256)) &&
    isTailnetView(s.tailnet) &&
    isHostnameView(s.hostname)
  );
}

function isAbout(v: unknown): v is About {
  const a = v as Partial<About> | null;
  return (
    typeof a === 'object' &&
    a !== null &&
    a.schema_version === 1 &&
    [a.version, a.commit, a.build_date, a.architecture, a.board_profile].every((x) => typeof x === 'string') &&
    Array.isArray(a.release_keys) &&
    a.release_keys.every((k) => typeof k === 'string')
  );
}

/** A fingerprint as the browsers show it: upper case with colons. */
export function colonHex(hex: string): string {
  return (hex.toUpperCase().match(/.{2}/g) ?? []).join(':');
}

/** An address of the device as a link the person can type (ADR 0012 N1). */
export function lanUrl(address: string): string {
  return `${LAN_SCHEME}//${address.includes(':') ? `[${address}]` : address}:8484`;
}

export type ReadResult<T> = { ok: true; value: T } | { ok: false; kind: 'session' | 'error' };

async function read<T>(url: string, check: (v: unknown) => v is T, fetchFn: typeof fetch): Promise<ReadResult<T>> {
  try {
    const res = await fetchFn(url, { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(10000) });
    if (await handleUnauthorized(res)) return { ok: false, kind: 'session' };
    if (!res.ok) return { ok: false, kind: 'error' };
    const body: unknown = await res.json();
    return check(body) ? { ok: true, value: body } : { ok: false, kind: 'error' };
  } catch {
    return { ok: false, kind: 'error' };
  }
}

export const fetchSettings = (fetchFn: typeof fetch = fetch) => read('/api/v1/settings', isSettingsView, fetchFn);
export const fetchAbout = (fetchFn: typeof fetch = fetch) => read('/api/v1/about', isAbout, fetchFn);

/** A change of the settings: the new view, or the typed code ('network' and 'shape' are the client's). */
export type ChangeResult = { ok: true; view: SettingsView } | { ok: false; code: string };

async function change(method: 'POST' | 'DELETE', url: string, body: unknown, fetchFn: typeof fetch, timeoutMs?: number): Promise<ChangeResult> {
  const r = method === 'POST' ? await postJSON(url, body, fetchFn, timeoutMs) : await request(method, url, body, fetchFn);
  if (!r.ok) return { ok: false, code: r.code };
  return isSettingsView(r.body) ? { ok: true, view: r.body } : { ok: false, code: 'shape' };
}

export const setLan = (on: boolean, fetchFn: typeof fetch = fetch) => change('POST', '/api/v1/settings', { op: 'set_lan', lan: on ? 'on' : 'off' }, fetchFn);
export const newCertificate = (fetchFn: typeof fetch = fetch) => change('POST', '/api/v1/settings', { op: 'new_certificate' }, fetchFn);
export const setOwnCa = (on: boolean, fetchFn: typeof fetch = fetch) => change('POST', '/api/v1/settings', { op: 'set_own_ca', own_ca: on ? 'on' : 'off' }, fetchFn);
export const confirmChange = (fetchFn: typeof fetch = fetch) => change('POST', '/api/v1/settings/confirm', {}, fetchFn);
export const dismissNotice = (fetchFn: typeof fetch = fetch) => change('DELETE', '/api/v1/settings/notice', undefined, fetchFn);
export const setTailnet = (on: boolean, fetchFn: typeof fetch = fetch) =>
  change('POST', '/api/v1/settings', { op: 'set_tailnet', tailnet: on ? 'on' : 'off' }, fetchFn);
export const setUpdateNotice = (on: boolean, fetchFn: typeof fetch = fetch) =>
  change('POST', '/api/v1/settings', { op: 'set_update_notice', update_notice: on ? 'on' : 'off' }, fetchFn);
// The root side may need up to 40 s for one operation (brokerclient.HostnameDeadline).
export const setHostname = (name: string, fetchFn: typeof fetch = fetch) =>
  change('POST', '/api/v1/settings', { op: 'set_hostname', hostname: name }, fetchFn, 45000);
