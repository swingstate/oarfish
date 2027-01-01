// The backup of the settings (ADR 0022): the password goes out once, the
// encrypted file comes back. Nothing of either is kept here.
import { fmt, has, msg, t } from './i18n';
import { csrfHeader, handleUnauthorized } from './session';

export const MIN_BACKUP_PASSWORD = 12;

export type BackupResult = { ok: true; file: Blob; id: string } | { ok: false; code: string };

async function post(path: string, body: unknown, fetchFn: typeof fetch, waitMs = 300000): Promise<{ ok: true; response: Response } | { ok: false; code: string }> {
  try {
    const r = await fetchFn(path, {
      method: 'POST',
      cache: 'no-store',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json', ...csrfHeader() },
      body: JSON.stringify(body),
      signal: AbortSignal.timeout(waitMs),
    });
    if (await handleUnauthorized(r)) return { ok: false, code: 'unauthorized' };
    if (!r.ok) {
      const answer = (await r.json().catch(() => null)) as { error?: { code?: unknown } } | null;
      return { ok: false, code: typeof answer?.error?.code === 'string' ? answer.error.code : 'backup_failed' };
    }
    return { ok: true, response: r };
  } catch {
    return { ok: false, code: 'network' };
  }
}

/** The parts a backup can hold in this release. */
export const BACKUP_PARTS = ['account', 'settings', 'shares', 'apps'] as const;
export type BackupPart = (typeof BACKUP_PARTS)[number];

export async function createBackup(password: string, sections: readonly BackupPart[], fetchFn: typeof fetch = fetch): Promise<BackupResult> {
  const r = await post('/api/v1/backup', { password, sections }, fetchFn);
  return r.ok ? { ok: true, file: await r.response.blob(), id: r.response.headers.get('X-Backup-Id') ?? '' } : r;
}

/** Says that the backup of this id reached its target; only then the notice goes. */
export async function markSaved(id: string, fetchFn: typeof fetch = fetch): Promise<void> {
  if (id !== '') await post('/api/v1/backup/saved', { id }, fetchFn);
}

export async function setBackupNotice(on: boolean, fetchFn: typeof fetch = fetch): Promise<{ ok: true } | { ok: false; code: string }> {
  const r = await post('/api/v1/backup/notice', { on }, fetchFn);
  return r.ok ? { ok: true } : r;
}

/** The copy that was made before the last restore. */
export async function fetchPreviousBackup(fetchFn: typeof fetch = fetch): Promise<{ ok: true; file: Blob } | { ok: false; code: string }> {
  const r = await post('/api/v1/backup/previous', {}, fetchFn);
  return r.ok ? { ok: true, file: await r.response.blob() } : r;
}

/** The largest file the service takes for a restore. */
export const MAX_RESTORE_BYTES = 256 * 1024;

export interface BackupPreview {
  created: string;
  hardware: string;
  release: string;
  account?: { username: string };
  settings?: { lan: boolean; tailnet: boolean; monitoring?: boolean };
  shares: { name: string; host: string; share: string; exists: boolean }[];
  apps?: { name: string; own?: boolean; here: boolean }[];
}

export interface RestoreReport {
  settings: string;
  account: string;
  shares: { name: string; result: string }[];
  monitoring?: string;
  apps?: { name: string; result: string }[];
  sign_in_again: boolean;
}

export interface RestoreChoice {
  password: string;
  file: string;
  account: boolean;
  settings: boolean;
  shares: boolean;
  apps: boolean;
  login_password: string;
  current_password: string;
}

export async function fileToBase64(file: Blob): Promise<string> {
  const bytes = new Uint8Array(await file.arrayBuffer());
  let binary = '';
  for (const b of bytes) binary += String.fromCharCode(b);
  return btoa(binary);
}

async function answer<T>(path: string, body: unknown, fetchFn: typeof fetch, waitMs?: number): Promise<{ ok: true; value: T } | { ok: false; code: string }> {
  const r = await post(path, body, fetchFn, waitMs);
  return r.ok ? { ok: true, value: (await r.response.json()) as T } : r;
}

export const inspectBackup = (password: string, file: string, fetchFn: typeof fetch = fetch) =>
  answer<BackupPreview>('/api/v1/backup/inspect', { password, file }, fetchFn);

export const restoreBackup = (choice: RestoreChoice, fetchFn: typeof fetch = fetch) =>
  // Each app is made anew in turn; that can take far longer than the rest.
  answer<RestoreReport>('/api/v1/backup/restore', choice, fetchFn, choice.apps ? 3600000 : undefined);

export function backupErrorText(code: string): string {
  if (code === 'network') return t.errorNetwork;
  const key = `backupErr.${code}`;
  // A reason without a sentence of its own is named, so that it can be passed on.
  return has(key) ? msg(key) : fmt('backupReason', { text: t['backupErr.backup_failed'], code });
}

export const BACKUP_SUFFIX = '.oarfish-backup';

/** The name of a file on a drive or a share: the day and the time, so that none replaces another. */
export function backupTargetName(now: Date = new Date()): string {
  const two = (n: number) => String(n).padStart(2, '0');
  return `${backupFileName(now).slice(0, -BACKUP_SUFFIX.length)}-${two(now.getHours())}${two(now.getMinutes())}${two(now.getSeconds())}${BACKUP_SUFFIX}`;
}

/** The name of the downloaded file, with the day. */
export function backupFileName(now: Date = new Date()): string {
  const two = (n: number) => String(n).padStart(2, '0');
  return `oarfish-${now.getFullYear()}-${two(now.getMonth() + 1)}-${two(now.getDate())}.oarfish-backup`;
}
