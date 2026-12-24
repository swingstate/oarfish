// The backup of the settings (ADR 0022): the password goes out once, the
// encrypted file comes back. Nothing of either is kept here.
import { has, msg, t } from './i18n';
import { handleUnauthorized } from './session';

export const MIN_BACKUP_PASSWORD = 12;

export type BackupResult = { ok: true; file: Blob } | { ok: false; code: string };

export async function createBackup(password: string, fetchFn: typeof fetch = fetch): Promise<BackupResult> {
  try {
    const r = await fetchFn('/api/v1/backup', {
      method: 'POST',
      cache: 'no-store',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ password }),
      signal: AbortSignal.timeout(180000),
    });
    if (await handleUnauthorized(r)) return { ok: false, code: 'unauthorized' };
    if (!r.ok) {
      const body = (await r.json().catch(() => null)) as { error?: { code?: unknown } } | null;
      return { ok: false, code: typeof body?.error?.code === 'string' ? body.error.code : 'backup_failed' };
    }
    return { ok: true, file: await r.blob() };
  } catch {
    return { ok: false, code: 'network' };
  }
}

export function backupErrorText(code: string): string {
  if (code === 'network') return t.errorNetwork;
  const key = `backupErr.${code}`;
  return has(key) ? msg(key) : t['backupErr.backup_failed'];
}

/** The name of the downloaded file, with the day. */
export function backupFileName(now: Date = new Date()): string {
  const two = (n: number) => String(n).padStart(2, '0');
  return `oarfish-${now.getFullYear()}-${two(now.getMonth() + 1)}-${two(now.getDate())}.oarfish-backup`;
}
