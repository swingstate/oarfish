// Sentences for the refusals of POST /api/v1/admin (ADR 0014 S3; backend
// internal/server/admin.go). Every code has its own sentence in both languages;
// anything else gets the generic sentence. The server's English message is
// never shown.
import { durationText } from './updateErrors';
import type { OpenFailure } from './admin.svelte';
import { fmt, has, msg, t } from './i18n';

/** The codes of a refused opening, each with its own sentence. */
export const adminCodes = ['wrong_password', 'too_many_grants', 'unavailable', 'internal', 'admin_unavailable', 'verifier_mismatch', 'open_rate_limited'] as const;

const known = <T extends string>(list: readonly T[], v: string): v is T => (list as readonly string[]).includes(v);

/** The sentence for a failed opening, and whether the password field is the one that is wrong. */
export function adminErrorText(r: OpenFailure): { text: string; password: boolean } {
  switch (r.kind) {
    case 'network':
      return { text: t.errorNetwork, password: false };
    case 'shape':
    case 'session':
      return { text: t.errorGeneric, password: false };
  }
  if (r.code === 'rate_limited') return { text: fmt('adminErr.rate_limited', { duration: durationText(r.retryAfter ?? 1) }), password: false };
  if (r.code === 'origin_rejected' || r.code === 'csrf_failed') return { text: t['updErr.request_rejected'], password: false };
  const key = `adminErr.${r.code}`;
  if (known(adminCodes, r.code) && has(key)) return { text: msg(key), password: r.code === 'wrong_password' };
  return { text: t.errorGeneric, password: false };
}
