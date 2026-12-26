// A small made-up hardware for the page Dateien: the tests and the development
// scenarios (src/dev/filesMock.ts) read it. Synthetic names only.
import type { FileEntry, Listing } from './files.svelte';
import type { Share } from './shares';

const day = 86400;
const base = 1_797_000_000;
const dir = (name: string, age = 1): FileEntry => ({ name, kind: 'directory', size: 0, mtime: base - age * day });
const file = (name: string, size: number, age = 1): FileEntry => ({ name, kind: 'file', size, mtime: base - age * day });
const used = (e: FileEntry): FileEntry => ({ ...e, used: ['navidrome'] });

interface Folder {
  entries: FileEntry[];
  /** Entries that are blocked and never listed. */
  blocked?: number;
}

const folders: Record<string, Folder> = {
  'home:': { entries: [dir('demo', 2)] },
  'home:demo': {
    blocked: 1,
    entries: [
      file('.profile', 807, 40),
      dir('Bilder', 3),
      dir('Dokumente', 1),
      dir('Musik', 60),
      dir('Skripte', 12),
      file('einkaufsliste.txt', 412, 2),
      file('grundriss.pdf', 1_843_201, 30),
      { name: 'letzte-sicherung', kind: 'link', size: 0, mtime: base - 5 * day },
      file('notizen.md', 6_310, 1),
      file('sicherung.tar.gz', 734_003_200, 5),
      file('wetterdaten-2026-sehr-langer-name-der-nicht-in-die-spalte-passt.csv', 9_402_113, 4),
    ],
  },
  'home:demo/Bilder': { entries: Array.from({ length: 450 }, (_, i) => file(`bild-${String(i + 1).padStart(4, '0')}.jpg`, 2_400_000 + i * 1013, 100 - (i % 90))) },
  'home:demo/Dokumente': { entries: [dir('Verträge', 20), file('brief.txt', 1_204, 3), file('<b>fett</b>.txt', 12, 3)] },
  'home:demo/Musik': { entries: [] },
  'home:demo/Skripte': { entries: [file('messung.sh', 940, 12)] },
  'home:demo/Dokumente/Verträge': { entries: [] },
  'media:': { entries: [dir('DEMO-STICK', 1)] },
  'media:DEMO-STICK': { entries: [dir('Filme', 9), file('readme.txt', 220, 9)] },
  'media:DEMO-STICK/Filme': { entries: [file('urlaub.mp4', 1_650_000_000, 9)] },
  'mnt:': { entries: [] },
  'mnt:nas': { entries: [dir('Filme', 9), dir('Musik', 30), file('liesmich.txt', 1_020, 45)] },
  'srv:': { entries: [used(dir('oarfish-apps', 2)), dir('www', 14)] },
  // Navidrome is installed; Jellyfin was removed and its folder was kept.
  'srv:oarfish-apps': { entries: [dir('jellyfin', 30), used(dir('navidrome', 2))] },
  'srv:oarfish-apps/navidrome': { entries: [used(dir('data', 2)), used(dir('music', 1))] },
  'srv:oarfish-apps/navidrome/data': { entries: [used(file('navidrome.db', 9_400_320, 1))] },
  'srv:oarfish-apps/navidrome/music': { entries: [file('lied.mp3', 7_204_113, 1)] },
  'srv:www': { entries: [file('index.html', 5_120, 14)] },
};

const text = '# Notizen\n\n- Lüfter bestellen\n- <script>alert(1)</script> bleibt Text\n\n' + 'Eine lange Zeile, die umbricht. '.repeat(12) + '\n';

export const filesRoots = ['home', 'media', 'mnt', 'srv'];

export interface FilesReply {
  status: number;
  body: unknown;
}

const refuse = (status: number, code: string): FilesReply => ({ status, body: { error: { code, message: 'mock', recovery: 'mock', correlation_id: 'mock' } } });

/** Two shares of other computers: one is connected, one is not. */
export const demoShares: Share[] = [
  { id: 'a'.repeat(32), name: 'nas', kind: 'smb', host: 'nas.example', share: 'medien', user: 'demo', mounted: true, reachable: true },
  { id: 'b'.repeat(32), name: 'archiv', kind: 'nfs', host: 'archiv.example', share: '/export/archiv', mounted: false, reachable: true },
];

/** The answer of the service to a request for files, or null for another path. */
export function filesReply(path: string, body: Record<string, unknown> = {}, pageSize = 200): FilesReply | null {
  if (path === '/api/v1/files') return { status: 200, body: { schema_version: 1, available: true } };
  if (path === '/api/v1/files/roots') return { status: 200, body: { schema_version: 1, roots: filesRoots } };
  const at = `${String(body.root)}:${String(body.path)}`;
  if (path === '/api/v1/files/list') {
    const folder = folders[at];
    if (!folder) return refuse(404, 'files_not_found');
    const byName = folder.entries.toSorted((a, b) => (a.name < b.name ? -1 : 1));
    const shown = byName.filter((e) => body.hidden === true || !e.name.startsWith('.'));
    const rest = shown.filter((e) => e.name > String(body.after ?? ''));
    const answer: Listing = {
      entries: rest.slice(0, pageSize),
      total: shown.length,
      left_out: byName.length - shown.length + (folder.blocked ?? 0),
      more: rest.length > pageSize,
    };
    return { status: 200, body: { schema_version: 1, ...answer } };
  }
  if (path === '/api/v1/files/view') return /\.(txt|md|csv|sh|html)$/.test(at) ? { status: 200, body: text } : refuse(409, 'files_not_text');
  if (path === '/api/v1/files/download') return at.endsWith('.mp4') ? refuse(409, 'files_too_large') : { status: 200, body: { schema_version: 1, ticket: '0123456789abcdef0123456789abcdef' } };
  // Changes (F3): a count answers at once, a change is done at the first question.
  const state = (op: string, extra: Record<string, unknown> = {}) => ({
    schema_version: 1, id: '0123456789abcdef', op, state: 'running', done: 0, total: 0, bytes: 0, entries: 0, skipped: 0, trashed: false, ...extra,
  });
  if (path === '/api/v1/files/upload') return body.name === 'da.txt' && body.replace !== true ? refuse(409, 'files_exists') : { status: 200, body: { schema_version: 1, ticket: 'f'.repeat(32), id: '0123456789abcdef' } };
  if (path.startsWith('/api/v1/files/upload/')) return { status: 200, body: state('files.upload', { state: 'done', code: 'success', entries: 1 }) };
  if (path === '/api/v1/files/change') {
    if (body.op === 'count') return { status: 200, body: state('count', { state: 'done', code: 'success', entries: 4, bytes: 2048 }) };
    if (body.op === 'trash_list') return { status: 200, body: state('files.trash_list', { state: 'done', code: 'success', entries: 1, items: [{ id: '0000000000001-0000000a', name: 'alt.txt', dir: 'demo', time: 1, bytes: 12, entries: 1 }] }) };
    if (body.op === undefined) return { status: 200, body: state('mkdir', { state: 'done', code: 'success', entries: 4 }) };
    return { status: 200, body: state(String(body.op)) };
  }
  if (path.startsWith('/api/v1/files/change?id=')) return { status: 200, body: state('copy', { state: 'done', code: 'success', entries: 4, bytes: 2048, done: 4, total: 4 }) };
  if (path === '/api/v1/files/change/cancel') return { status: 200, body: { schema_version: 1 } };
  return null;
}

/** The answer as a Response: a view is text, everything else JSON. */
export function filesResponse(r: FilesReply): Response {
  return new Response(typeof r.body === 'string' ? r.body : JSON.stringify(r.body), { status: r.status });
}
