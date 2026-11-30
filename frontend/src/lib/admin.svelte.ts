// The administration mode: opening and ending it, and the one rule the pages
// follow (ADR 0014 S3, TR1b-1; docs/UI.md, "Administration mode"). An action
// that changes something asks `withAdmin` to run it. If the mode is open, the
// action runs at once. If not, the password dialog opens once, and when the
// mode is open the action goes on. If the service says the mode is closed after
// all (it ended on the way), the dialog opens again once and the action is sent
// again. The password is a parameter of `openAdmin` only: it is never kept here,
// never logged and never part of a URL. Nothing here throws.
import { adminIsOpen, adoptAdmin, clearAdmin, isAdminView } from './adminState.svelte';
import { postJSON, request } from './session';

export type OpenFailure = { ok: false; kind: 'network' } | { ok: false; kind: 'shape' } | { ok: false; kind: 'session' } | { ok: false; kind: 'error'; code: string; retryAfter: number | null };
export type OpenResult = { ok: true } | OpenFailure;

const answered = (body: unknown): boolean => {
  const b = body as { schema_version?: unknown; admin?: unknown } | null;
  return typeof b === 'object' && b !== null && b.schema_version === 1 && isAdminView(b.admin);
};

/** POST /api/v1/admin: opens the mode with the password. */
export async function openAdmin(password: string, fetchFn: typeof fetch = fetch): Promise<OpenResult> {
  const r = await postJSON('/api/v1/admin', { password }, fetchFn);
  if (!r.ok) {
    if (r.code === 'network') return { ok: false, kind: 'network' };
    if (r.code === 'unauthenticated' || r.code === 'setup_required') return { ok: false, kind: 'session' };
    return { ok: false, kind: 'error', code: r.code, retryAfter: r.retryAfter };
  }
  if (r.status !== 200 || !answered(r.body)) return { ok: false, kind: 'shape' };
  adoptAdmin((r.body as { admin: Parameters<typeof adoptAdmin>[0] }).admin);
  return { ok: true };
}

/** DELETE /api/v1/admin: ends the mode. The page shows it closed whatever the answer. */
export async function closeAdmin(fetchFn: typeof fetch = fetch): Promise<void> {
  clearAdmin();
  await request('DELETE', '/api/v1/admin', undefined, fetchFn);
}

// ---- the dialog ---------------------------------------------------------------

type Waiter = (opened: boolean) => void;
let waiters: Waiter[] = [];
let asking = $state(false);

/** Whether the password dialog is wanted now. AdminDialog.svelte shows it. */
export function adminAsked(): boolean {
  return asking;
}

/** The dialog reports its end: the mode is open, or the person cancelled. */
export function adminAnswered(opened: boolean): void {
  asking = false;
  const w = waiters;
  waiters = [];
  for (const f of w) f(opened);
}

/** Resolves true when the mode is open; opens the dialog first when it is not. False: cancelled. */
export function ensureAdmin(): Promise<boolean> {
  if (adminIsOpen()) return Promise.resolve(true);
  return new Promise((resolve) => {
    waiters.push(resolve);
    asking = true;
  });
}

/**
 * Runs `run` in the mode. `refused` says that the service found the mode closed
 * (the code admin_required); then the dialog opens again and `run` is sent once
 * more. Null: the person cancelled the dialog and nothing was sent.
 */
export async function withAdmin<T>(run: () => Promise<T>, refused: (r: T) => boolean): Promise<T | null> {
  if (!(await ensureAdmin())) return null;
  const first = await run();
  if (!refused(first)) return first;
  clearAdmin();
  if (!(await ensureAdmin())) return null;
  return run();
}
