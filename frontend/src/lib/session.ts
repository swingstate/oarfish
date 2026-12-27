// Client for the access-control endpoints (docs/AUTH.md, ADR 0009).
//
// The CSRF token lives in this module's variable and nowhere else: not in
// localStorage, sessionStorage, a cookie, the address or a log. The session
// cookie itself is HttpOnly; the page never sees it. Every state-changing
// request sends the token in X-Oarfish-CSRF and its body as JSON.

import { adoptProfile } from './profile.svelte';
import { adoptAdmin, clearAdmin, isAdminView, type AdminView } from './adminState.svelte';

export type SessionState = 'setup_required' | 'login_required' | 'mfa_required' | 'authenticated';

/** GET /api/v1/session (schema_version 1). The other fields exist only when authenticated. */
export interface SessionInfo {
  schema_version: number;
  state: SessionState;
  username?: string;
  csrf_token?: string;
  display_name?: string;
  start_folder?: string;
  expires_at?: string;
  idle_expires_at?: string;
  idle_timeout_seconds?: number;
  /** Whether the administration mode of this session is open (ADR 0014 S3); present when authenticated. */
  admin?: AdminView;
}

let csrf: string | null = null;
// The signed-in user's name, for the user menu and the account page. Not a secret.
let user: string | null = null;

/** The name of the signed-in administrator, or null. */
export function sessionUser(): string | null {
  return user;
}

/** Why the app has to leave the signed-in pages. */
export type SessionLoss = 'expired' | 'setup_required';

let lossListener: ((reason: SessionLoss) => void) | null = null;

/** The app registers the one listener that returns to the login or setup page. */
export function onSessionLost(listener: (reason: SessionLoss) => void): () => void {
  lossListener = listener;
  return () => {
    if (lossListener === listener) lossListener = null;
  };
}

/** Forgets the CSRF token and tells the app that the session is gone. */
export function sessionLost(reason: SessionLoss): void {
  csrf = null;
  user = null;
  clearAdmin();
  lossListener?.(reason);
}

/** For tests: whether a CSRF token is held. */
export function hasCsrfToken(): boolean {
  return csrf !== null;
}

/** Forgets the CSRF token (logout). */
export function forgetSession(): void {
  csrf = null;
  user = null;
  clearAdmin();
}

function isSessionInfo(v: unknown): v is SessionInfo {
  const s = v as Partial<SessionInfo> | null;
  return (
    typeof s === 'object' &&
    s !== null &&
    s.schema_version === 1 &&
    (s.state === 'setup_required' || s.state === 'login_required' || s.state === 'mfa_required' || s.state === 'authenticated') &&
    (s.state !== 'authenticated' || (typeof s.username === 'string' && typeof s.csrf_token === 'string')) &&
    (s.admin === undefined || isAdminView(s.admin))
  );
}

function adopt(s: SessionInfo): SessionInfo {
  const signedIn = s.state === 'authenticated';
  csrf = signedIn ? (s.csrf_token ?? null) : null;
  user = signedIn ? (s.username ?? null) : null;
  adoptAdmin(signedIn ? s.admin : undefined);
  adoptProfile(signedIn ? (s.display_name ?? '') : '', signedIn ? (s.start_folder ?? '') : '');
  return s;
}

export type SessionResult = { ok: true; session: SessionInfo } | { ok: false };

/** Asks the server for the session state. Never throws. It does not extend the session. */
export async function fetchSession(fetchFn: typeof fetch = fetch, timeoutMs = 5000): Promise<SessionResult> {
  try {
    const res = await fetchFn('/api/v1/session', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(timeoutMs) });
    if (!res.ok) return { ok: false };
    const body: unknown = await res.json();
    if (!isSessionInfo(body)) return { ok: false };
    return { ok: true, session: adopt(body) };
  } catch {
    return { ok: false };
  }
}

/** Reads the typed error code of an API answer, or '' when there is none. */
async function errorOf(res: Response): Promise<{ code: string; retryAfter: number | null }> {
  let code = '';
  let retryAfter: number | null = null;
  try {
    const body = (await res.json()) as { error?: { code?: unknown; retry_after_seconds?: unknown } };
    if (typeof body.error?.code === 'string') code = body.error.code;
    if (typeof body.error?.retry_after_seconds === 'number') retryAfter = body.error.retry_after_seconds;
  } catch {
    // no JSON body
  }
  if (retryAfter === null) {
    const header = Number(res.headers.get('Retry-After'));
    if (Number.isFinite(header) && header > 0) retryAfter = header;
  }
  return { code, retryAfter };
}

/**
 * Called by the read clients (device, metrics) for every answer. A 401 that
 * says the session is gone sends the app back to the login or setup page; it
 * returns true then.
 */
export async function handleUnauthorized(res: Response): Promise<boolean> {
  if (res.status !== 401) return false;
  const { code } = await errorOf(res);
  sessionLost(code === 'setup_required' ? 'setup_required' : 'expired');
  return true;
}

export type ActionResult =
  | { ok: true; session: SessionInfo | null }
  | { ok: false; code: string; retryAfter: number | null; clockOffMinutes?: number };

/** The answer of a state-changing request: the JSON body (null without one), or the typed error code. */
export type SendResult =
  | { ok: true; status: number; body: unknown }
  | { ok: false; code: string; retryAfter: number | null; clockOffMinutes?: number };

// A one-time code is accepted one step of 30 seconds before and after (ADR
// 0024 T1); from this difference on, the clock is named (T11).
const clockToleranceMs = 45_000;

/** How far the server's clock is from this one, in minutes, when it matters for a code. */
function clockOff(res: Response, now = Date.now()): number | undefined {
  const server = Date.parse(res.headers.get('Date') ?? '');
  const off = Math.abs(now - server);
  return off > clockToleranceMs ? Math.max(1, Math.round(off / 60_000)) : undefined;
}

/**
 * The protection header of a state-changing request, for a caller that needs the
 * answer itself (a file). Everything else uses request or postJSON.
 */
export function csrfHeader(): Record<string, string> {
  return csrf === null ? {} : { 'X-Oarfish-CSRF': csrf };
}

export async function request(method: 'POST' | 'DELETE', url: string, body: unknown, fetchFn: typeof fetch, timeoutMs = 20000, as: 'json' | 'text' = 'json'): Promise<SendResult> {
  const headers: Record<string, string> = { 'Content-Type': 'application/json' };
  if (csrf !== null) headers['X-Oarfish-CSRF'] = csrf;
  let res: Response;
  try {
    res = await fetchFn(url, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      cache: 'no-store',
      credentials: 'same-origin',
      signal: AbortSignal.timeout(timeoutMs),
    });
  } catch {
    return { ok: false, code: 'network', retryAfter: null };
  }
  if (!res.ok) {
    const err = await errorOf(res);
    // Only these two mean the session is gone; a wrong password is an answer to show.
    if (res.status === 401 && (err.code === 'unauthenticated' || err.code === 'setup_required')) {
      sessionLost(err.code === 'setup_required' ? 'setup_required' : 'expired');
    }
    const off = err.code === 'wrong_code' ? clockOff(res) : undefined;
    return { ok: false, code: err.code || 'unknown', retryAfter: err.retryAfter, ...(off === undefined ? {} : { clockOffMinutes: off }) };
  }
  if (as === 'text') {
    // A body that ends early is a failed request, not a short text.
    try {
      return { ok: true, status: res.status, body: await res.text() };
    } catch {
      return { ok: false, code: 'network', retryAfter: null };
    }
  }
  try {
    return { ok: true, status: res.status, body: (await res.json()) as unknown };
  } catch {
    return { ok: true, status: res.status, body: null };
  }
}

/**
 * A state-changing JSON request to another API route (the update routes), with
 * the CSRF token of this module and the same session-loss handling as login and
 * password change. Never throws. The request is given up after timeoutMs (20 s;
 * the power route needs longer, because the broker answers inside it).
 */
export function postJSON(url: string, body: unknown, fetchFn: typeof fetch = fetch, timeoutMs = 20000): Promise<SendResult> {
  return request('POST', url, body, fetchFn, timeoutMs);
}

/**
 * The content of a file to an upload ticket. It has no time limit of its own:
 * the caller ends it with the signal. Never throws.
 */
export async function putContent(url: string, content: Blob, signal: AbortSignal, fetchFn: typeof fetch = fetch): Promise<SendResult> {
  const headers: Record<string, string> = { 'Content-Type': 'application/octet-stream' };
  if (csrf !== null) headers['X-Oarfish-CSRF'] = csrf;
  let res: Response;
  try {
    res = await fetchFn(url, { method: 'PUT', headers, body: content, cache: 'no-store', credentials: 'same-origin', signal });
  } catch {
    return { ok: false, code: signal.aborted ? 'files_cancelled' : 'network', retryAfter: null };
  }
  if (!res.ok) {
    const err = await errorOf(res);
    if (res.status === 401 && (err.code === 'unauthenticated' || err.code === 'setup_required')) {
      sessionLost(err.code === 'setup_required' ? 'setup_required' : 'expired');
    }
    return { ok: false, code: err.code || 'unknown', retryAfter: err.retryAfter };
  }
  return { ok: true, status: res.status, body: await res.json().catch(() => null) };
}

async function send(method: 'POST' | 'DELETE', url: string, body: unknown, fetchFn: typeof fetch): Promise<ActionResult> {
  const result = await request(method, url, body, fetchFn);
  if (!result.ok) return result;
  return { ok: true, session: isSessionInfo(result.body) ? adopt(result.body) : null };
}

export function login(username: string, password: string, fetchFn: typeof fetch = fetch): Promise<ActionResult> {
  return send('POST', '/api/v1/session', { username, password }, fetchFn);
}

/** The second step of a sign-in while the second factor is on (ADR 0024). */
export function loginCode(code: string, trust = false, fetchFn: typeof fetch = fetch): Promise<ActionResult> {
  return send('POST', '/api/v1/session/mfa', trust ? { code, trust } : { code }, fetchFn);
}

export function setup(setupToken: string, username: string, password: string, fetchFn: typeof fetch = fetch): Promise<ActionResult> {
  return send('POST', '/api/v1/setup', { setup_token: setupToken, username, password }, fetchFn);
}

export async function logout(fetchFn: typeof fetch = fetch): Promise<ActionResult> {
  const result = await send('DELETE', '/api/v1/session', undefined, fetchFn);
  forgetSession();
  return result;
}

export function changePassword(currentPassword: string, newPassword: string, fetchFn: typeof fetch = fetch): Promise<ActionResult> {
  return send('POST', '/api/v1/account/password', { current_password: currentPassword, new_password: newPassword }, fetchFn);
}

// ---- local checks before sending (the server checks again) ---------------

/** Unicode code points, as the server counts them. */
export const codePoints = (s: string): number => [...s].length;

export const usernamePattern = /^[a-z0-9._-]{1,32}$/;

/** The error code the server would give for a new password, or null. Length only; the list check is the server's. */
export function passwordProblem(password: string): string | null {
  const n = codePoints(password);
  if (n < 12) return 'password_too_short';
  if (n > 128) return 'password_too_long';
  return null;
}
