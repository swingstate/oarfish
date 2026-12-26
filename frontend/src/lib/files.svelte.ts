// Client and shared state of the page Dateien (ADR 0017 F-10, F2). A path goes
// in a request body, never in an address, and the position of the two panes is
// kept in memory only: a reload shows the folders again. Names and content come
// from the hardware and are text, never markup. Nothing here throws.
import { forgetUserLink, loadUserLink, ownPlace } from './hardwareUser.svelte';
import { startFolder } from './profile.svelte';
import { appTemplate, knownTemplate } from './appTemplates';
import { lang } from './lang.svelte';
import { waitText } from './authErrors';
import { formatDateTime, formatDay } from './format';
import type { IconName } from './icons';
import type { Share } from './shares';
import { fmt, has, msg, t } from './i18n';
import { handleUnauthorized, postJSON, request, type SendResult, putContent } from './session';

export type EntryKind = 'directory' | 'file' | 'link' | 'other';

export interface FileEntry {
  name: string;
  kind: EntryKind;
  size: number;
  /** Seconds since 1970. */
  mtime: number;
  /** Containers use it: it is not deleted, renamed or moved. The apps, none when it is not known which. */
  used?: string[];
}

export interface Listing {
  entries: FileEntry[];
  total: number;
  left_out: number;
  more: boolean;
}

/** Where a pane is: no root is the list of the folders that Oarfish offers. */
export interface Place {
  root: string | null;
  path: string;
}

export type Answer<T> = { ok: true; value: T } | { ok: false; code: string; retryAfter: number | null };

/** The directory of each root (ADR 0017 F-1), for the path line. */
const rootDirs: Readonly<Record<string, string>> = { home: '/home', media: '/media', mnt: '/mnt', srv: '/srv' };
export const rootDir = (id: string): string => (Object.hasOwn(rootDirs, id) ? rootDirs[id]! : id);
export const rootLabel = (id: string): string => (has(`filesRoot.${id}`) ? msg(`filesRoot.${id}`) : rootDir(id));

/** How much a folder holds, in words. */
export const footText = (n: number, d: number): string => fmt(n === 1 ? 'filesFootOne' : 'filesFoot', { n: String(n), d: String(d) });

/** A place as a path of the system. */
export const placeText = (root: string, path: string): string => rootDir(root) + (path === '' ? '' : '/' + path);

// ---- shared state -------------------------------------------------------

const start = (): [Place, Place] => [
  { root: null, path: '' },
  { root: null, path: '' },
];

let available = $state(false);
let places: [Place, Place] = start();

/** Whether the page exists: the root side of this hardware knows the operations. */
export function filesAvailable(): boolean {
  return available;
}

export async function loadFilesAvailable(fetchFn: typeof fetch = fetch): Promise<void> {
  const r = await getJSON('/api/v1/files', fetchFn);
  // The start folder "own" needs the name of the linked user first.
  if (startFolder() === 'own') await loadUserLink(fetchFn);
  available = r.ok && isObj(r.value) && r.value.available === true;
}

/** Forgets the entry and the positions (logout). */
export function forgetFiles(): void {
  available = false;
  places = start();
  forgetUserLink();
}

/** The position of a pane, kept while another page is shown. */
// A pane that was never moved opens at the start folder of the account, if one is chosen.
const moved = [false, false];
function startPlace(): Place {
  if (startFolder() === 'own') return ownPlace() ?? { root: null, path: '' };
  return { root: startFolder() || null, path: '' };
}
export const placeOf = (pane: 0 | 1): Place => (!moved[pane] && places[pane].root === null ? startPlace() : places[pane]);
export function keepPlace(pane: 0 | 1, p: Place): void {
  // The first listing at the start folder is not a move.
  const s = startPlace();
  moved[pane] ||= !(p.path === s.path && p.root === s.root);
  places[pane] = p;
}

// ---- requests -----------------------------------------------------------

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const isCount = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v);
const kinds: readonly unknown[] = ['directory', 'file', 'link', 'other'];
const shape = { ok: false, code: 'shape', retryAfter: null } as const;

function isEntry(v: unknown): v is FileEntry {
  return isObj(v) && typeof v.name === 'string' && kinds.includes(v.kind) && isCount(v.size) && isCount(v.mtime) && (v.used === undefined || (Array.isArray(v.used) && v.used.every((a) => typeof a === 'string')));
}

function isListing(v: unknown): v is Listing {
  return isObj(v) && Array.isArray(v.entries) && v.entries.every(isEntry) && isCount(v.total) && isCount(v.left_out) && typeof v.more === 'boolean';
}

export async function getJSON(url: string, fetchFn: typeof fetch): Promise<Answer<unknown>> {
  try {
    const res = await fetchFn(url, { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(30000) });
    if (await handleUnauthorized(res)) return { ok: false, code: 'unauthenticated', retryAfter: null };
    const body = (await res.json()) as unknown;
    if (res.ok) return { ok: true, value: body };
    const e = isObj(body) && isObj(body.error) ? body.error : {};
    return { ok: false, code: typeof e.code === 'string' ? e.code : 'unknown', retryAfter: typeof e.retry_after_seconds === 'number' ? e.retry_after_seconds : null };
  } catch {
    return { ok: false, code: 'network', retryAfter: null };
  }
}

export async function fetchRoots(fetchFn: typeof fetch = fetch): Promise<Answer<string[]>> {
  const r = await getJSON('/api/v1/files/roots', fetchFn);
  if (!r.ok) return r;
  const roots = isObj(r.value) ? r.value.roots : null;
  return Array.isArray(roots) && roots.every((x): x is string => typeof x === 'string') ? { ok: true, value: roots } : shape;
}

/** One page of a folder; after is the last name of the page before. */
export async function fetchListing(root: string, path: string, after: string, hidden: boolean, fetchFn: typeof fetch = fetch): Promise<Answer<Listing>> {
  const r = await postJSON('/api/v1/files/list', { root, path, after, hidden }, fetchFn, 30000);
  if (!r.ok) return r;
  return isListing(r.body) ? { ok: true, value: r.body } : shape;
}

/** The text of a file, at most 1 MiB. */
export async function fetchText(root: string, path: string, fetchFn: typeof fetch = fetch): Promise<Answer<string>> {
  const r: SendResult = await request('POST', '/api/v1/files/view', { root, path }, fetchFn, 40000, 'text');
  if (!r.ok) return r;
  return typeof r.body === 'string' ? { ok: true, value: r.body } : shape;
}

/**
 * Starts a download. The request that names the file gets a ticket; the browser
 * then saves the file itself, so the page never holds it.
 */
export async function startDownload(root: string, path: string, fetchFn: typeof fetch = fetch): Promise<Answer<null>> {
  const r = await postJSON('/api/v1/files/download', { root, path }, fetchFn, 30000);
  if (!r.ok) return r;
  const ticket = isObj(r.body) ? r.body.ticket : null;
  if (typeof ticket !== 'string' || !/^[0-9a-f]{32}$/.test(ticket)) return shape;
  const a = document.createElement('a');
  a.href = '/api/v1/files/download/' + ticket;
  a.download = '';
  a.hidden = true;
  document.body.append(a);
  a.click();
  a.remove();
  return { ok: true, value: null };
}

// ---- helpers ------------------------------------------------------------

export const joinPath = (path: string, name: string): string => (path === '' ? name : `${path}/${name}`);

/** The folder above; above a root is the list of the roots. */
export function parentOf(p: Place): Place {
  if (p.path === '') return { root: null, path: '' };
  const cut = p.path.lastIndexOf('/');
  return { root: p.root, path: cut < 0 ? '' : p.path.slice(0, cut) };
}

/** Folders first, then by name without regard to case. */
export function sorted(entries: readonly FileEntry[]): FileEntry[] {
  const byName = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });
  const rank = (e: FileEntry) => (e.kind === 'directory' ? 0 : 1);
  return entries.toSorted((a, b) => rank(a) - rank(b) || byName.compare(a.name, b.name) || (a.name < b.name ? -1 : 1));
}

/** The time of an entry; a drive can carry one that no calendar has. */
export function timeText(seconds: number): string {
  const d = new Date(seconds * 1000);
  return Number.isNaN(d.getTime()) ? t.unknownValue : (formatDateTime(d.toISOString()) ?? t.unknownValue);
}

/** Only the day, for the column of the list. */
export function dayText(seconds: number): string {
  const d = new Date(seconds * 1000);
  return Number.isNaN(d.getTime()) ? t.unknownValue : (formatDay(d.toISOString()) ?? t.unknownValue);
}

export type FileType = 'doc' | 'image' | 'music' | 'video' | 'archive' | 'text';
const endings: Record<FileType, RegExp> = {
  doc: /\.(pdf|docx?|odt|rtf|xlsx?|ods|pptx?|odp|epub)$/i,
  image: /\.(jpe?g|png|gif|webp|svg|heic|bmp|tiff?|avif)$/i,
  music: /\.(mp3|flac|ogg|opus|m4a|wav|aac)$/i,
  video: /\.(mp4|mkv|avi|mov|webm|m4v|mpe?g)$/i,
  archive: /\.(zip|tar|tgz|gz|xz|bz2|zst|7z|rar)$/i,
  text: /\.(txt|md|csv|log|json|ya?ml|toml|ini|conf|cfg|xml|html?|css|js|ts|py|sh|go|c|h|service)$/i,
};

/** What the ending of a name says; the content is not read. Null for another ending. */
export function fileType(name: string): FileType | null {
  return (Object.keys(endings) as FileType[]).find((k) => endings[k].test(name)) ?? null;
}

const typeIcons: Record<FileType, IconName> = { doc: 'file', image: 'image', music: 'music', video: 'video', archive: 'archive', text: 'code' };
export function fileIcon(e: FileEntry): IconName {
  if (e.kind === 'directory') return 'folder';
  if (e.kind === 'link') return 'link';
  if (e.kind === 'other') return 'info';
  const type = fileType(e.name);
  return type ? typeIcons[type] : 'file';
}

export interface FileFilter {
  text: string;
  kind: '' | 'directory' | 'file' | FileType;
  size: '' | 'small' | 'medium' | 'large';
  time: '' | 'today' | 'week' | 'older';
}
export const noFilter = (): FileFilter => ({ text: '', kind: '', size: '', time: '' });

/**
 * Whether an entry passes the search and the filter. Size and time are about
 * files: a folder stays, so that one can still go into it.
 */
export function passes(e: FileEntry, f: FileFilter, now: Date = new Date()): boolean {
  const want = f.text.trim().toLocaleLowerCase();
  if (want !== '' && !e.name.toLocaleLowerCase().includes(want)) return false;
  const folder = e.kind === 'directory';
  if (f.kind === 'directory' && !folder) return false;
  if (f.kind !== '' && f.kind !== 'directory' && e.kind !== 'file') return false;
  if (f.kind !== '' && f.kind !== 'directory' && f.kind !== 'file' && fileType(e.name) !== f.kind) return false;
  if (folder) return true;
  const mib = 1 << 20;
  if (f.size !== '' && e.kind !== 'file') return false;
  if (f.size === 'small' && e.size > mib) return false;
  if (f.size === 'medium' && (e.size <= mib || e.size > 100 * mib)) return false;
  if (f.size === 'large' && e.size <= 100 * mib) return false;
  const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime() / 1000;
  const week = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 6).getTime() / 1000;
  if (f.time === 'today' && e.mtime < midnight) return false;
  if (f.time === 'week' && e.mtime < week) return false;
  if (f.time === 'older' && e.mtime >= week) return false;
  return true;
}

/** The share a place is in: the shares are folders of /mnt with their names. */
export function shareAt(p: Place, shares: readonly Share[]): Share | undefined {
  if (p.root !== 'mnt' || p.path === '') return undefined;
  const first = p.path.split('/')[0];
  return shares.find((s) => s.name === first);
}

/** Who uses these entries, by the names the page Apps shows. */
export function usersText(entries: readonly FileEntry[]): string {
  const apps = [...new Set(entries.flatMap((e) => e.used ?? []))].map((a) => {
    const id = knownTemplate(a);
    return id ? appTemplate(id).name : a;
  });
  if (apps.length === 0) return t.filesUsedByOne;
  return apps.length > 3 ? t.filesUsedByMany : new Intl.ListFormat(lang(), { type: 'conjunction' }).format(apps);
}

/** Why an entry stays where it is. */
export const usedText = (e: FileEntry): string => fmt(e.kind === 'directory' ? 'filesUsedFolder' : 'filesUsedFile', { apps: usersText([e]) });

/** The sentence for an error code; the server's own message is never shown. */
export function filesErrorText(code: string, retryAfter: number | null, download = false): string {
  if (code === 'rate_limited') return waitText(retryAfter);
  if (code === 'network') return t.errorNetwork;
  if (code === 'files_too_large' && download) return t['filesErr.files_too_large_download'];
  const key = `filesErr.${code}`;
  return has(key) ? msg(key) : t.errorGeneric;
}

// ---- changes (F3) -------------------------------------------------------

export type ChangeOp = 'mkdir' | 'rename' | 'move' | 'copy' | 'delete' | 'count' | 'trash_list' | 'restore' | 'trash_empty' | 'symlink' | 'chmod' | 'pack' | 'unpack';

/** What the page sends; the names are in the body only. */
export interface ChangeBody {
  op: ChangeOp;
  root: string;
  path: string;
  names?: string[];
  name?: string;
  new_name?: string;
  dest_root?: string;
  dest_path?: string;
  replace?: boolean;
  expect?: number;
  permanent?: boolean;
  target?: string;
  mode?: number;
  recursive?: boolean;
}

export interface ChangeState {
  id: string;
  op: string;
  state: 'running' | 'done';
  code?: string;
  done: number;
  total: number;
  bytes: number;
  entries: number;
  skipped: number;
  trashed: boolean;
  /** restore: what did not get its old place or name. */
  elsewhere?: number;
  /** files_exists: the name that is taken. */
  name?: string;
  /** trash_list. */
  items?: TrashItem[];
}

export interface TrashItem {
  id: string;
  name: string;
  dir: string;
  time: number;
  bytes: number;
  entries: number;
}

function isState(v: unknown): v is ChangeState {
  return (
    isObj(v) &&
    typeof v.id === 'string' &&
    (v.state === 'running' || v.state === 'done') &&
    isCount(v.done) &&
    isCount(v.total) &&
    isCount(v.bytes) &&
    isCount(v.entries) &&
    isCount(v.skipped) &&
    typeof v.trashed === 'boolean' &&
    (v.code === undefined || typeof v.code === 'string')
  );
}

/** Starts a change; a count answers with its numbers at once. Needs the administration mode, except the count. */
export async function sendChange(body: ChangeBody, fetchFn: typeof fetch = fetch): Promise<Answer<ChangeState>> {
  const r = await postJSON('/api/v1/files/change', body, fetchFn, 30000);
  if (!r.ok) return r;
  return isState(r.body) ? { ok: true, value: r.body } : shape;
}

/** How far a change is. */
export async function fetchChange(id: string, fetchFn: typeof fetch = fetch): Promise<Answer<ChangeState>> {
  const r = await getJSON('/api/v1/files/change?id=' + encodeURIComponent(id), fetchFn);
  if (!r.ok) return r;
  return isState(r.value) ? { ok: true, value: r.value } : shape;
}

/** Ends a running change; what was done stays. */
export async function cancelChange(id: string, fetchFn: typeof fetch = fetch): Promise<void> {
  await postJSON('/api/v1/files/change/cancel', { id }, fetchFn, 30000);
}

/** The share of the space a trash may take; null when there are no files here. */
export async function fetchTrashPercent(fetchFn: typeof fetch = fetch): Promise<number | null> {
  const r = await getJSON('/api/v1/files/settings', fetchFn);
  return r.ok && isObj(r.value) && typeof r.value.trash_percent === 'number' ? r.value.trash_percent : null;
}

export async function saveTrashPercent(percent: number, fetchFn: typeof fetch = fetch): Promise<Answer<number>> {
  const r = await postJSON('/api/v1/files/settings', { trash_percent: percent }, fetchFn);
  if (!r.ok) return r;
  return isObj(r.body) && typeof r.body.trash_percent === 'number' ? { ok: true, value: r.body.trash_percent } : shape;
}

/** The first step of an upload: the hardware checks and answers a ticket. */
export async function prepareUpload(body: { root: string; path: string; name: string; size: number; replace: boolean; base_size?: number; base_mtime?: number }, fetchFn: typeof fetch = fetch): Promise<Answer<{ ticket: string; id: string }>> {
  const r = await postJSON('/api/v1/files/upload', body, fetchFn, 30000);
  if (!r.ok) return r;
  const b = r.body;
  return isObj(b) && typeof b.ticket === 'string' && /^[0-9a-f]{32}$/.test(b.ticket) && typeof b.id === 'string' ? { ok: true, value: { ticket: b.ticket, id: b.id } } : shape;
}

/** The second step: the content. */
export async function sendUpload(ticket: string, content: Blob, signal: AbortSignal, fetchFn: typeof fetch = fetch): Promise<{ ok: true; trashed: boolean } | { ok: false; code: string; retryAfter: number | null }> {
  const r = await putContent('/api/v1/files/upload/' + ticket, content, signal, fetchFn);
  // trashed: a saved file's old version went into the trash.
  return r.ok ? { ok: true, trashed: (r.body as { trashed?: unknown } | null)?.trashed === true } : r;
}
