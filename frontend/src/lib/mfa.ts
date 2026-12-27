// The second factor of the sign-in on the account page (ADR 0024). The secret
// and the recovery codes are only held by the card while they are shown.
import { handleUnauthorized, postJSON } from './session';

export interface TrustedBrowser {
  id: string;
  client: string;
  created_at: string;
  expires_at: string;
  current: boolean;
}

export interface MfaStatus {
  enabled: boolean;
  recovery_codes_left: number;
  /** Present once, in the answer that made them. */
  recovery_codes?: string[];
  trusted_browsers?: TrustedBrowser[];
}

export interface Enrolment {
  secret: string;
  otpauth_uri: string;
}

export type MfaAnswer<T> = { ok: true; value: T } | { ok: false; code: string; retryAfter: number | null; clockOffMinutes?: number };

function isStatus(v: unknown): v is MfaStatus {
  const s = v as Partial<MfaStatus> | null;
  return typeof s?.enabled === 'boolean' && typeof s.recovery_codes_left === 'number' && (s.recovery_codes === undefined || Array.isArray(s.recovery_codes)) && (s.trusted_browsers === undefined || Array.isArray(s.trusted_browsers));
}

export async function fetchMfa(fetchFn: typeof fetch = fetch): Promise<MfaStatus | null> {
  try {
    const res = await fetchFn('/api/v1/account/mfa', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(20000) });
    if ((await handleUnauthorized(res)) || !res.ok) return null;
    const body: unknown = await res.json();
    return isStatus(body) ? body : null;
  } catch {
    return null;
  }
}

async function send<T>(path: string, body: unknown, is: (v: unknown) => v is T): Promise<MfaAnswer<T>> {
  const r = await postJSON(`/api/v1/account/mfa/${path}`, body);
  if (!r.ok) return r;
  return is(r.body) ? { ok: true, value: r.body } : { ok: false, code: 'unknown', retryAfter: null };
}

const isEnrolment = (v: unknown): v is Enrolment => {
  const e = v as Partial<Enrolment> | null;
  return typeof e?.secret === 'string' && typeof e.otpauth_uri === 'string' && e.otpauth_uri.startsWith('otpauth://totp/');
};

export const startEnrolment = (password: string) => send('setup', { password }, isEnrolment);
export const enableMfa = (code: string) => send('enable', { code }, isStatus);
export const disableMfa = (password: string, code: string) => send('disable', { password, code }, isStatus);
export const newRecoveryCodes = (password: string, code: string) => send('recovery', { password, code }, isStatus);
export const untrust = (body: { id: string } | { all: true }) => send('trusted', body, isStatus);
