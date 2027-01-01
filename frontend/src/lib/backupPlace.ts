// Writing a backup to a drive or a share and reading it back (ADR 0022, B-5):
// the upload and the download of Files, so the rules of Files hold. Loaded only
// with the page Sicherung.
import { fetchChange, fetchListing, prepareUpload, sendChange, sendUpload } from './files.svelte';
import { loadUserLink } from './hardwareUser.svelte';
import { postJSON } from './session';

export type PlaceResult = { ok: true } | { ok: false; code: string; retryAfter: number | null };

export async function writeToPlace(root: string, path: string, name: string, file: Blob): Promise<PlaceResult> {
  const first = await prepareUpload({ root, path, name, size: file.size, replace: false });
  if (!first.ok) return first;
  const second = await sendUpload(first.value.ticket, file, AbortSignal.timeout(120000));
  return second.ok ? { ok: true } : second;
}

/** The name proposed for the folder of the backups. */
export const BACKUP_FOLDER = 'oarfish-backups';

export const validFolderName = (name: string): boolean => name !== '' && !name.includes('/') && !name.startsWith('.');

/** The own folder on the system drive: of the linked user, else the only one there is. */
export async function homeFolder(): Promise<string | null> {
  const linked = (await loadUserLink())?.name;
  if (linked) return linked;
  const r = await fetchListing('home', '', '', false);
  const folders = r.ok ? r.value.entries.filter((e) => e.kind === 'directory') : [];
  return folders.length === 1 ? folders[0]!.name : null;
}

/** Makes the folder of the backups; one that is there already is used. */
export async function ensureFolder(root: string, path: string, name: string): Promise<PlaceResult> {
  let r = await sendChange({ op: 'mkdir', root, path, name });
  for (let i = 0; r.ok && r.value.state === 'running' && i < 60; i++) {
    await new Promise((done) => setTimeout(done, 300));
    r = await fetchChange(r.value.id);
  }
  const code = r.ok ? (r.value.state === 'done' ? (r.value.code ?? 'success') : 'network') : r.code;
  return code === 'success' || code === 'files_exists' ? { ok: true } : { ok: false, code, retryAfter: r.ok ? null : r.retryAfter };
}

/** The content of a backup file, at most `limit` bytes. */
export async function readFromPlace(root: string, path: string, limit: number): Promise<{ ok: true; file: File } | { ok: false; code: string; retryAfter: number | null }> {
  const failed = { ok: false, code: 'network', retryAfter: null } as const;
  const first = await postJSON('/api/v1/files/download', { root, path }, fetch, 30000);
  if (!first.ok) return first;
  const ticket = (first.body as { ticket?: unknown } | null)?.ticket;
  if (typeof ticket !== 'string' || !/^[0-9a-f]{32}$/.test(ticket)) return failed;
  try {
    const r = await fetch('/api/v1/files/download/' + ticket, { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(120000) });
    if (!r.ok || Number(r.headers.get('Content-Length') ?? 0) > limit) return { ok: false, code: 'not_a_backup', retryAfter: null };
    const content = await r.blob();
    return { ok: true, file: new File([content], path.slice(path.lastIndexOf('/') + 1)) };
  } catch {
    return failed;
  }
}
