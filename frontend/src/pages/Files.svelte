<script lang="ts">
  import Badge from '../components/Badge.svelte';
  import Dialog from '../components/Dialog.svelte';
  import FilePane from '../components/FilePane.svelte';
  import TextEditor from '../components/TextEditor.svelte';
  import MenuList from '../components/MenuList.svelte';
  import SharesDialog from '../components/SharesDialog.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import Switch from '../components/Switch.svelte';
  import { onDestroy } from 'svelte';
  import { cancelChange, fetchChange, fetchText, filesErrorText, joinPath, rootDir, sendChange, startDownload, timeText, fetchListing, type ChangeBody, type ChangeState, type FileEntry, type TrashItem, prepareUpload, sendUpload } from '../lib/files.svelte';
  import { formatBytes } from '../lib/format';
  import { fmt, msg, t } from '../lib/i18n';
  import { grouped, type MenuEntry } from '../lib/menu';
  import { ensureAdmin } from '../lib/admin.svelte';
  import { adminIsOpen } from '../lib/adminState.svelte';

  // The page Dateien (ADR 0017, F2 and F3; docs/UI.md, "Files page"): two panes.
  // Reading needs the session. Changing needs the administration mode: without
  // it the page shows one button that unlocks it, and no control that changes
  // anything. A change that is big is counted first and confirmed with its
  // numbers; it then runs on the hardware and the page follows it.
  const panes = [0, 1] as const;
  let active = $state<0 | 1>(0);
  let hidden = $state(false);
  let labels = $state(['', '']);

  interface Viewed {
    root: string;
    path: string;
    name: string;
    text: string | null;
    error: string | null;
  }
  let viewed = $state<Viewed | null>(null);
  let downloading = $state(false);

  // ---- changes (F3) ----------------------------------------------------------
  type Kind = 'new' | 'rename' | 'copy' | 'move' | 'delete' | 'newfile' | 'link' | 'chmod' | 'pack' | 'unpack';
  /** These are counted before they run. */
  const counts = (j: { kind: Kind; recursive: boolean }): boolean => ['copy', 'move', 'delete', 'pack'].includes(j.kind) || (j.kind === 'chmod' && j.recursive);
  interface Job {
    kind: Kind;
    root: string;
    path: string;
    names: string[];
    destRoot: string;
    destPath: string;
    /** The entries and bytes the count found, null while it runs. */
    counted: { entries: number; bytes: number; skipped: number } | null;
    text: string;
    replace: boolean;
    permanent: boolean;
    error: string | null;
    busy: boolean;
    target: string;
    /** chmod: the permission bits, whether a folder is chosen and whether what is inside changes too. */
    mode: number;
    folders: boolean;
    recursive: boolean;
    /** The name that is taken: the second question before anything is replaced. */
    taken: string | null;
  }
  interface Trash {
    root: string;
    path: string;
    items: TrashItem[] | null;
    chosen: string[];
    /** Emptying is asked a second time. */
    sure: boolean;
    error: string | null;
  }
  let trash = $state<Trash | null>(null);
  let job = $state<Job | null>(null);
  let running = $state<ChangeState | null>(null);
  let last: Job | null = null;
  let notice = $state<string | null>(null);
  let poller: ReturnType<typeof setTimeout> | undefined;
  let paneRefs: Array<FilePane | undefined> = $state([undefined, undefined]);
  onDestroy(() => clearTimeout(poller));

  const mayChange = $derived(adminIsOpen());

  // ---- upload (A3.6) ----------------------------------------------------------
  let uploading = $state<{ name: string; index: number; count: number; bytes: number; size: number } | null>(null);
  /** A name that is taken: the upload waits for the answer. */
  let ask = $state<{ name: string; answer: (a: 'replace' | 'skip' | 'stop') => void } | null>(null);
  let chooser: HTMLInputElement | undefined = $state();
  let abort: AbortController | undefined;
  onDestroy(() => {
    abort?.abort();
    ask?.answer('stop');
  });
  const busy = $derived(!!running || !!uploading);

  function question(name: string): Promise<'replace' | 'skip' | 'stop'> {
    return new Promise((resolve) => {
      ask = {
        name,
        answer: (a) => {
          ask = null;
          resolve(a);
        },
      };
    });
  }

  /** One file after the other into the folder of a pane. */
  async function upload(files: File[], pane: 0 | 1): Promise<void> {
    notice = null;
    const to = paneRefs[pane]!.where();
    if (files.length === 0 || busy || job) return;
    if (to.root === null || to.path === '') {
      notice = t.filesUploadNoPlace;
      return;
    }
    if (!(await ensureAdmin())) return;
    const root = to.root;
    let done = 0;
    let failed: string | null = null;
    abort = new AbortController();
    const signal = abort.signal;
    for (const [index, file] of files.entries()) {
      uploading = { name: file.name, index: index + 1, count: files.length, bytes: 0, size: file.size };
      const body = { root, path: to.path, name: file.name, size: file.size, replace: false };
      let ticket = await prepareUpload(body);
      if (!ticket.ok && ticket.code === 'files_exists') {
        const a = await question(file.name);
        if (a === 'stop') break;
        if (a === 'skip') continue;
        ticket = await prepareUpload({ ...body, replace: true });
      }
      if (signal.aborted) break;
      if (!ticket.ok) {
        failed = file.name + ': ' + filesErrorText(ticket.code, ticket.retryAfter);
        break;
      }
      const id = ticket.value.id;
      const look = setInterval(async () => {
        const s = await fetchChange(id);
        if (s.ok && uploading?.name === file.name && s.value.state === 'running') uploading.bytes = s.value.bytes;
      }, 700);
      const sent = await sendUpload(ticket.value.ticket, file, signal);
      clearInterval(look);
      if (!sent.ok) {
        if (sent.code !== 'files_cancelled') failed = file.name + ': ' + filesErrorText(sent.code, sent.retryAfter);
        break;
      }
      done++;
    }
    uploading = null;
    notice = failed ?? (signal.aborted ? t.filesStopped : fmt('filesUploaded', { n: String(done) }));
    void paneRefs[0]?.reload();
    void paneRefs[1]?.reload();
  }

  function chosen(): void {
    const files = [...(chooser?.files ?? [])];
    if (chooser) chooser.value = '';
    void upload(files, active);
  }

  // ---- drag and drop (A3.7) ---------------------------------------------------
  let dragFrom: 0 | 1 | null = null;

  function dragOver(event: DragEvent, pane: 0 | 1): void {
    if (!mayChange || busy || job) return;
    const types = event.dataTransfer?.types ?? [];
    if ((dragFrom !== null && dragFrom !== pane) || (dragFrom === null && types.includes('Files'))) event.preventDefault();
  }

  /** Nothing happens on the drop alone: the dialog of the keys follows. */
  function drop(event: DragEvent, pane: 0 | 1): void {
    if (!mayChange || busy || job) return;
    event.preventDefault();
    if (dragFrom !== null) {
      if (dragFrom === pane) return;
      active = dragFrom;
      dragFrom = null;
      begin(event.shiftKey ? 'move' : 'copy');
      return;
    }
    // A folder cannot be uploaded; only files come along.
    const items = [...(event.dataTransfer?.items ?? [])];
    const files = [...(event.dataTransfer?.files ?? [])].filter((_, i) => !items[i]?.webkitGetAsEntry?.()?.isDirectory);
    void upload(files, pane);
  }

  async function unlock(): Promise<void> {
    await ensureAdmin();
  }

  function begin(kind: Kind): void {
    notice = null;
    const here = paneRefs[active]!.selection();
    const other = paneRefs[active === 0 ? 1 : 0]!.where();
    if (here.root === null) return;
    if (kind !== 'new' && kind !== 'newfile' && kind !== 'link' && here.names.length === 0) {
      notice = t.filesSelectFirst;
      return;
    }
    if ((kind === 'copy' || kind === 'move') && other.root === null) {
      notice = t.filesOneRoot;
      return;
    }
    job = {
      kind, root: here.root, path: here.path, names: here.names, destRoot: other.root ?? '', destPath: other.path,
      counted: null, text: kind === 'rename' ? (here.names[0] ?? '') : kind === 'pack' ? (here.names[0] ?? '') + '.zip' : '', replace: false, permanent: false, error: null, busy: false, taken: null,
      target: '', mode: here.entries.some((e) => e.kind === 'directory') ? 0o755 : 0o644, folders: here.entries.some((e) => e.kind === 'directory'), recursive: false,
    };
    if (counts(job)) void count();
  }

  const titles = $derived<Record<Kind, string>>({
    new: t.filesDlgNewTitle, rename: t.filesDlgRenameTitle, copy: t.filesDlgCopyTitle, move: t.filesDlgMoveTitle, delete: t.filesDlgDeleteTitle,
    newfile: t.filesNewFile, link: t.filesLink, chmod: t.filesRights, pack: t.filesPack, unpack: t.filesUnpack,
  });
  const goTexts = $derived<Record<Kind, string>>({
    new: t.filesDlgCreate, rename: t.filesDlgRename, copy: t.filesDlgCopy, move: t.filesDlgMove, delete: t.filesDlgDelete,
    newfile: t.filesDlgCreate, link: t.filesDlgCreate, chmod: t.filesDlgApply, pack: t.filesPack, unpack: t.filesUnpack,
  });

  async function count(): Promise<void> {
    const mine = job;
    if (!mine) return;
    const r = await sendChange({ op: 'count', root: mine.root, path: mine.path, names: mine.names });
    if (job !== mine) return;
    if (r.ok) mine.counted = { entries: r.value.entries, bytes: r.value.bytes, skipped: r.value.skipped };
    else mine.error = filesErrorText(r.code, r.retryAfter);
  }

  function body(j: Job): ChangeBody {
    // Everything the count saw, links included: more than this and nothing happens.
    const expect = j.counted ? j.counted.entries + j.counted.skipped : undefined;
    switch (j.kind) {
      case 'new':
        return { op: 'mkdir', root: j.root, path: j.path, name: j.text.trim() };
      case 'rename':
        return { op: 'rename', root: j.root, path: j.path, names: j.names, new_name: j.text.trim(), replace: j.replace };
      case 'link':
        return { op: 'symlink', root: j.root, path: j.path, name: j.text.trim(), target: j.target };
      case 'chmod':
        return { op: 'chmod', root: j.root, path: j.path, names: j.names, mode: j.mode, recursive: j.recursive, expect: j.recursive ? expect : undefined };
      case 'pack':
        return { op: 'pack', root: j.root, path: j.path, names: j.names, name: j.text.trim(), expect };
      case 'unpack':
        return { op: 'unpack', root: j.root, path: j.path, names: j.names };
      case 'delete':
        return { op: 'delete', root: j.root, path: j.path, names: j.names, expect, permanent: j.permanent };
      case 'newfile':
        throw new Error('a new file is an upload');
      default:
        return { op: j.kind as 'copy' | 'move', root: j.root, path: j.path, names: j.names, dest_root: j.destRoot, dest_path: j.destPath, replace: j.replace, expect };
    }
  }

  /** The trash of the place the active pane is in: its first folder. */
  async function openTrash(): Promise<void> {
    notice = null;
    const here = paneRefs[active]!.where();
    if (here.root === null || here.path === '') {
      notice = t.filesTrashNoPlace;
      return;
    }
    if (!(await ensureAdmin())) return;
    trash = { root: here.root, path: here.path, items: null, chosen: [], sure: false, error: null };
    const mine = trash;
    const r = await sendChange({ op: 'trash_list', root: mine.root, path: mine.path });
    if (trash !== mine) return;
    if (r.ok) mine.items = r.value.items ?? [];
    else mine.error = filesErrorText(r.code, r.retryAfter);
  }

  async function changeTrash(body: ChangeBody): Promise<void> {
    const mine = trash;
    if (!mine || !(await ensureAdmin())) return;
    const r = await sendChange(body);
    if (!r.ok) {
      mine.error = filesErrorText(r.code, r.retryAfter);
      return;
    }
    trash = null;
    last = null;
    running = r.value;
    follow(r.value.id);
  }

  async function go(): Promise<void> {
    const mine = job;
    if (!mine || mine.busy) return;
    // Nothing runs before its count is shown.
    if (counts(mine) && !mine.counted) return;
    if (!(await ensureAdmin())) return;
    mine.busy = true;
    mine.error = null;
    if (mine.kind === 'newfile') return void newFile(mine);
    const r = await sendChange(body(mine));
    mine.busy = false;
    if (!r.ok) {
      if (r.code === 'files_needs_permanent') mine.permanent = true;
      else if (r.code === 'files_exists' && ['copy', 'move', 'rename'].includes(mine.kind)) mine.taken = mine.kind === 'rename' ? mine.text.trim() : (mine.names[0] ?? '');
      else mine.error = filesErrorText(r.code, r.retryAfter);
      return;
    }
    job = null;
    last = mine;
    running = r.value;
    follow(r.value.id);
  }

  // ---- editing (A3.14) --------------------------------------------------------
  let editing = $state<{ root: string; path: string; name: string; size: number; mtime: number; pane: 0 | 1 } | null>(null);

  function edit(): void {
    notice = null;
    const pane = paneRefs[active]!;
    const entry = pane.current();
    const at = pane.where();
    if (at.root === null || entry?.kind !== 'file') notice = t.filesSelectFile;
    else if (entry.size > 1 << 20) notice = t['filesErr.files_too_large'];
    else editing = { root: at.root, path: at.path, name: entry.name, size: entry.size, mtime: entry.mtime, pane: active };
  }

  function edited(saved: boolean, kept?: boolean): void {
    editing = null;
    if (!saved) return;
    notice = kept ? t.filesSaved : t.filesSavedNoOld;
    void paneRefs[0]?.reload();
    void paneRefs[1]?.reload();
  }

  /** An empty file, made as an upload of nothing, and opened. */
  async function newFile(mine: Job): Promise<void> {
    const name = mine.text.trim();
    const ticket = await prepareUpload({ root: mine.root, path: mine.path, name, size: 0, replace: false });
    const sent = ticket.ok ? await sendUpload(ticket.value.ticket, new Blob([]), new AbortController().signal) : ticket;
    mine.busy = false;
    if (!sent.ok) {
      mine.error = filesErrorText(sent.code, sent.retryAfter);
      return;
    }
    const pane = active;
    job = null;
    void paneRefs[0]?.reload();
    void paneRefs[1]?.reload();
    const listing = await fetchListing(mine.root, mine.path, '', hidden);
    const made = listing.ok ? listing.value.entries.find((e) => e.name === name) : undefined;
    if (made) editing = { root: mine.root, path: mine.path, name, size: made.size, mtime: made.mtime, pane };
  }

  function follow(id: string): void {
    clearTimeout(poller);
    poller = setTimeout(async () => {
      const r = await fetchChange(id);
      if (!r.ok) {
        running = null;
        notice = filesErrorText(r.code, r.retryAfter);
        return;
      }
      running = r.value;
      if (r.value.state === 'running') return follow(id);
      finished(r.value);
    }, 400);
  }

  function finished(s: ChangeState): void {
    running = null;
    // What does not fit in the trash is only known when the worker has looked:
    // the dialog comes back with the second question.
    if (s.code === 'files_needs_permanent' && last?.kind === 'delete' && !last.permanent) {
      job = { ...last, permanent: true, error: filesErrorText(s.code, null), busy: false };
      notice = null;
      return;
    }
    // Nothing was done: ask before anything is replaced.
    if (s.code === 'files_exists' && s.name && last && ['copy', 'move', 'rename'].includes(last.kind) && !last.replace) {
      job = { ...last, taken: s.name, error: null, busy: false };
      notice = null;
      return;
    }
    if (s.code === 'success' && s.op === 'files.restore') {
      notice = fmt('filesRestored', { entries: String(s.entries) }) + (s.elsewhere ? ' ' + fmt('filesRestoredElsewhere', { n: String(s.elsewhere) }) : '');
      void paneRefs[0]?.reload();
      void paneRefs[1]?.reload();
      return;
    }
    if (s.code === 'success' && s.op === 'files.trash_empty') {
      notice = t.filesTrashEmptied;
      return;
    }
    notice = s.code === 'success' ? (s.trashed ? fmt('filesFinishedTrash', { entries: String(s.entries) }) : s.entries > 0 ? fmt('filesFinishedCounts', { entries: String(s.entries) }) : t.filesFinished) : filesErrorText(s.code ?? 'files_write_failed', null);
    // An archive holds no hidden file, key or link: say that something is not in it.
    if (s.code === 'success' && s.skipped > 0 && (s.op === 'files.pack' || s.op === 'files.unpack')) notice += ' ' + fmt('filesFinishedSkipped', { n: String(s.skipped) });
    void paneRefs[0]?.reload();
    void paneRefs[1]?.reload();
  }

  async function stop(): Promise<void> {
    if (running) await cancelChange(running.id);
  }

  // ---- menus (A3.7) -----------------------------------------------------------
  let sort = $state<'name' | 'size' | 'time'>('name');
  let showSize = $state(true);
  let showTime = $state(true);
  let filtering = $state(false);
  let single = $state(false);
  let menu = $state<{ id: string; label: string; entries: MenuEntry[]; at?: { x: number; y: number }; from: HTMLElement | null } | null>(null);
  interface Properties {
    name: string;
    kind: FileEntry['kind'];
    size: number | null;
    mtime: FileEntry['mtime'];
    /** What a folder holds; null while it is counted. */
    inside: { entries: number; bytes: number } | null;
    error: string | null;
  }
  let properties = $state<Properties | null>(null);

  const other = (): 0 | 1 => (active === 0 ? 1 : 0);

  function viewCurrent(): void {
    notice = null;
    const pane = paneRefs[active]!;
    const entry = pane.current();
    const at = pane.where();
    if (at.root === null || entry?.kind !== 'file') notice = t.filesSelectFile;
    else void view(at.root, joinPath(at.path, entry.name), entry);
  }

  async function downloadCurrent(): Promise<void> {
    const pane = paneRefs[active]!;
    const entry = pane.current();
    const at = pane.where();
    if (at.root === null || entry?.kind !== 'file') return;
    notice = null;
    const r = await startDownload(at.root, joinPath(at.path, entry.name));
    if (!r.ok) notice = filesErrorText(r.code, r.retryAfter, true);
  }

  async function showProperties(): Promise<void> {
    const pane = paneRefs[active]!;
    const entry = pane.current();
    const at = pane.where();
    if (at.root === null || !entry) return;
    properties = { name: entry.name, kind: entry.kind, size: entry.kind === 'file' ? entry.size : null, mtime: entry.mtime, inside: null, error: null };
    const mine = properties;
    if (entry.kind !== 'directory') return;
    const r = await sendChange({ op: 'count', root: at.root, path: at.path, names: [entry.name] });
    if (properties !== mine) return;
    if (r.ok) mine.inside = { entries: r.value.entries, bytes: r.value.bytes };
    else mine.error = filesErrorText(r.code, r.retryAfter);
  }

  const item = (id: string, label: string, run: () => void, extra: { key?: string; checked?: boolean } = {}): MenuEntry => ({ id, label, run, ...extra });

  let sharing = $state(false);
  const menuTitles = $derived({ file: t.filesMenuFile, edit: t.filesMenuEdit, view: t.filesMenuView, go: t.filesMenuGo, net: t.filesMenuNet });
  type MenuId = keyof typeof menuTitles;

  /** The entries that apply now: what does not work is not shown. */
  function entriesOf(id: MenuId): MenuEntry[] {
    const pane = paneRefs[active]!;
    const at = pane.where();
    const inFolder = at.root !== null;
    const here = pane.selection();
    const entry = pane.current();
    const write = mayChange && !busy && inFolder;
    const some = write && here.names.length > 0;
    switch (id) {
      case 'file':
        return [
          ...(entry?.kind === 'file' ? [item('view', t.filesView, viewCurrent, { key: 'F3' }), item('download', t.filesDownload, () => void downloadCurrent())] : []),
          ...(entry ? [item('properties', t.filesProperties, () => void showProperties())] : []),
          ...(write && entry?.kind === 'file' ? [item('edit', t.filesEdit, edit, { key: 'F4' })] : []),
          ...(write ? [item('new', t.filesFnNew, () => begin('new'), { key: 'F7' }), item('newfile', t.filesNewFile, () => begin('newfile')), item('upload', t.filesUpload, () => chooser?.click()), item('link', t.filesLink, () => begin('link'))] : []),
          ...(some ? [item('rename', t.filesFnRename, () => begin('rename'), { key: 'F2' }), item('delete', t.filesFnDelete, () => begin('delete'), { key: 'F8' }), item('pack', t.filesPack, () => begin('pack')), item('chmod', t.filesRights, () => begin('chmod'))] : []),
          ...(write && entry?.kind === 'file' && /\.(zip|tar|tar\.gz|tgz)$/i.test(entry.name) ? [item('unpack', t.filesUnpack, () => begin('unpack'))] : []),
          ...(mayChange ? [] : [item('unlock', t.filesUnlock, () => void unlock())]),
        ];
      case 'edit':
        return [
          ...(inFolder ? [item('select-all', t.filesSelectAll, () => pane.selectAll()), item('invert', t.filesInvert, () => pane.invert())] : []),
          ...(some ? [item('copy', t.filesFnCopy, () => begin('copy'), { key: 'F5' }), item('move', t.filesFnMove, () => begin('move'), { key: 'F6' })] : []),
        ];
      case 'view':
        return [
          item('hidden', t.filesHidden, () => (hidden = !hidden), { checked: hidden }),
          item('filter', t.filesFilter, () => (filtering = !filtering), { checked: filtering }),
          item('sort-name', t.filesSortName, () => (sort = 'name'), { checked: sort === 'name' }),
          item('sort-size', t.filesBySize, () => (sort = 'size'), { checked: sort === 'size' }),
          item('sort-time', t.filesByTime, () => (sort = 'time'), { checked: sort === 'time' }),
          item('col-size', t.filesColumnSize, () => (showSize = !showSize), { checked: showSize }),
          item('col-time', t.filesColumnTime, () => (showTime = !showTime), { checked: showTime }),
          item('single', t.filesSinglePane, () => (single = !single), { checked: single }),
          item('refresh', t.filesRefresh, () => void Promise.all(paneRefs.map((r) => r?.reload()))),
        ];
      case 'net':
        return [item('shares', t.sharesTitle, () => (sharing = true))];
      case 'go':
        return [
          ...(inFolder ? [item('up', t.filesUp, () => pane.goUp()), item('roots', t.filesRoots, () => pane.goRoots())] : []),
          item('other', t.filesOtherPane, () => (active = other())),
          ...(mayChange && !busy && inFolder ? [item('trash', t.filesTrash, () => void openTrash())] : []),
        ];
    }
  }

  const allEntries = (): MenuEntry[] => grouped((Object.keys(menuTitles) as MenuId[]).map((id) => ({ title: menuTitles[id], entries: entriesOf(id) })));

  function openMenu(id: MenuId | 'all' | 'row', at?: { x: number; y: number }): void {
    if (menu?.id === id && id !== 'row') {
      menu = null;
      return;
    }
    const from = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    // The menu of a row has the same functions, without the view of the page.
    const entries = id === 'all' ? allEntries() : id === 'row' ? [...entriesOf('file'), ...entriesOf('edit')] : entriesOf(id);
    menu = { id, label: id === 'all' || id === 'row' ? t.filesMenu : menuTitles[id], entries, at, from };
  }

  /** Below the button that opens a list; the list moves inside the window by itself. */
  function below(event: MouseEvent): { x: number; y: number } {
    const box = (event.currentTarget as HTMLElement).getBoundingClientRect();
    return { x: box.left, y: box.bottom };
  }

  function closeMenu(back: boolean): void {
    const from = menu?.from;
    menu = null;
    if (back) from?.focus();
  }

  /** The function keys work where the cursor is in a pane. */
  function onKeys(event: KeyboardEvent): void {
    if (job || editing || menu || event.altKey || event.ctrlKey || event.metaKey) return;
    if (!(event.target instanceof HTMLElement) || !event.target.closest('[role="grid"]')) return;
    if (event.key === 'F4' && mayChange && !busy) {
      event.preventDefault();
      edit();
      return;
    }
    if (event.key === 'F3' || event.key === 'F9') {
      event.preventDefault();
      if (event.key === 'F3') viewCurrent();
      else openMenu('all');
      return;
    }
    const kinds: Record<string, Kind> = { F2: 'rename', F5: 'copy', F6: 'move', F7: 'new', F8: 'delete' };
    const kind = kinds[event.key];
    if (kind === undefined || !mayChange || busy) return;
    event.preventDefault();
    begin(kind);
  }

  const sizeOf = (n: number): string => formatBytes(n) ?? '';
  const placeText = (root: string, path: string): string => rootDir(root) + (path === '' ? '' : '/' + path);

  async function view(root: string, path: string, entry: FileEntry): Promise<void> {
    viewed = { root, path, name: entry.name, text: null, error: null };
    const mine = viewed;
    const r = await fetchText(root, path);
    if (viewed !== mine) return;
    if (r.ok) viewed.text = r.value;
    else viewed.error = filesErrorText(r.code, r.retryAfter);
  }

  async function download(): Promise<void> {
    if (!viewed || downloading) return;
    const mine = viewed;
    downloading = true;
    const r = await startDownload(mine.root, mine.path);
    downloading = false;
    if (viewed === mine) mine.error = r.ok ? null : filesErrorText(r.code, r.retryAfter, true);
  }
</script>

<PageHeader title={t.navFiles}>
  {#snippet aside()}
    {#if !mayChange}<Badge tone="neutral" icon="lock">{t.filesReadOnly}</Badge>{/if}
  {/snippet}
</PageHeader>

<svelte:window onkeydown={onKeys} />

<div class="files" data-testid="files-page">
  <div class="menubar">
    <div class="menus wide" role="toolbar" aria-label={t.filesMenu}>
      {#each Object.entries(menuTitles) as [id, title] (id)}
        <div class="drop">
          <button type="button" aria-haspopup="menu" aria-expanded={menu?.id === id} data-testid="menubar-{id}" onclick={() => openMenu(id as MenuId)}>{title}</button>
          {#if menu?.id === id}<MenuList label={menu.label} entries={menu.entries} onclose={closeMenu} />{/if}
        </div>
      {/each}
    </div>
    <div class="drop narrow">
      <button type="button" aria-haspopup="menu" aria-expanded={menu?.id === 'all'} data-testid="menubar-all" onclick={(e) => openMenu('all', below(e))}>{t.filesMenu}</button>
    </div>
    {#if !mayChange}
      <button type="button" data-testid="unlock" onclick={() => void unlock()}>{t.filesUnlock}</button>
      <span class="hint">{t.filesReadOnlyHint}</span>
    {/if}
    {#if mayChange}<input type="file" multiple hidden bind:this={chooser} onchange={chosen} data-testid="files-chooser" />{/if}
  </div>
  {#if notice}<p class="notice" role="status" data-testid="files-notice">{notice}</p>{/if}
  {#if running}
    <div class="run" role="status" data-testid="files-running">
      <progress max={Math.max(1, running.total)} value={running.done} aria-label={t.filesRunning}></progress>
      <span>{running.total > 0 ? fmt('filesProgress', { done: String(running.done), total: String(running.total), size: sizeOf(running.bytes) }) : t.filesRunning}</span>
      <button type="button" onclick={() => void stop()}>{t.filesStop}</button>
    </div>
  {/if}
  {#if uploading}
    <div class="run" role="status" data-testid="files-uploading">
      <progress max={Math.max(1, uploading.size)} value={uploading.bytes} aria-label={t.filesUpload}></progress>
      <span>{fmt('filesUploading', { name: uploading.name, i: String(uploading.index), n: String(uploading.count) })}</span>
      <button type="button" onclick={() => abort?.abort()}>{t.filesStop}</button>
    </div>
  {/if}
  <div class="bar">
    <div class="choice" class:single role="group" aria-label={t.filesPaneChoice}>
      {#each panes as p (p)}
        <button type="button" class="truncate" aria-pressed={active === p} onclick={() => (active = p)}>{p + 1}: {labels[p]}</button>
      {/each}
    </div>
    <div class="switch"><Switch label={t.filesHidden} checked={hidden} onchange={(v) => (hidden = v)} testid="hidden-switch" /></div>
  </div>
  <div class="panes" class:single>
    {#each panes as p (p)}
      <!-- svelte-ignore a11y_no_static_element_interactions (dropping is a second way; the buttons do the same) -->
      <div class="slot" class:away={active !== p} class:off={single && active !== p} data-testid="slot-{p + 1}" ondragover={(e) => dragOver(e, p)} ondrop={(e) => drop(e, p)}>
        <FilePane bind:this={paneRefs[p]} pane={p} active={active === p} {hidden} onactive={() => (active = p)} onview={(root, path, e) => void view(root, path, e)} onplace={(l) => (labels[p] = l)} {sort} {showSize} {showTime} {filtering} oncontext={(at) => openMenu('row', at)} drag={mayChange && !busy ? (on) => (dragFrom = on ? p : null) : undefined} />
      </div>
    {/each}
  </div>
  <div class="tools" role="toolbar" aria-label={t.filesToolbar}>
    {#if mayChange}<button type="button" data-testid="fn-rename" onclick={() => begin('rename')} disabled={busy}><kbd>F2</kbd> {t.filesFnRename}</button>{/if}
    <button type="button" data-testid="fn-view" onclick={viewCurrent}><kbd>F3</kbd> {t.filesView}</button>
    {#if mayChange}
      <button type="button" data-testid="fn-edit" onclick={edit} disabled={busy}><kbd>F4</kbd> {t.filesEdit}</button>
      <button type="button" data-testid="fn-copy" onclick={() => begin('copy')} disabled={busy}><kbd>F5</kbd> {t.filesFnCopy}</button>
      <button type="button" data-testid="fn-move" onclick={() => begin('move')} disabled={busy}><kbd>F6</kbd> {t.filesFnMove}</button>
      <button type="button" data-testid="fn-new" onclick={() => begin('new')} disabled={busy}><kbd>F7</kbd> {t.filesFnNew}</button>
      <button type="button" data-testid="fn-delete" onclick={() => begin('delete')} disabled={busy}><kbd>F8</kbd> {t.filesFnDelete}</button>
    {/if}
    <button type="button" aria-haspopup="menu" data-testid="fn-menu" onclick={(e) => openMenu('all', below(e))}><kbd>F9</kbd> {t.filesMenu}</button>
  </div>
</div>

{#if menu && (menu.id === 'all' || menu.id === 'row')}
  <MenuList label={menu.label} entries={menu.entries} at={menu.at ?? { x: 8, y: 8 }} onclose={closeMenu} />
{/if}

{#if properties}
  {@const q = properties}
  <Dialog id="files-properties" title={t.filesProperties} onclose={() => (properties = null)}>
    <dl data-testid="files-properties-list">
      <dt>{t.filesDlgName}</dt>
      <dd>{q.name}</dd>
      <dt>{t.filesPropKind}</dt>
      <dd>{msg(`filesKind.${q.kind}`)}</dd>
      {#if q.size !== null}<dt>{t.filesSortSize}</dt><dd>{sizeOf(q.size)}</dd>{/if}
      <dt>{t.filesSortTime}</dt>
      <dd>{timeText(q.mtime)}</dd>
      {#if q.kind === 'directory'}
        <dt>{t.filesPropInside}</dt>
        <dd role="status">{q.inside ? fmt('filesDlgCount', { entries: String(q.inside.entries), size: sizeOf(q.inside.bytes) }) : q.error ? q.error : t.filesDlgCounting}</dd>
      {/if}
    </dl>
    <div class="actions"><button type="button" onclick={() => (properties = null)}>{t.actClose}</button></div>
  </Dialog>
{/if}

{#if sharing}
  <SharesDialog
    onclose={() => (sharing = false)}
    onopen={(name) => {
      sharing = false;
      paneRefs[active]!.goTo({ root: 'mnt', path: name });
    }}
  />
{/if}

{#if editing}
  <TextEditor root={editing.root} path={editing.path} name={editing.name} size={editing.size} mtime={editing.mtime} onclose={edited} />
{/if}

{#if job}
  {@const j = job}
  <Dialog id="files-change" title={titles[j.kind]} onclose={() => (job = null)}>
    <form
      onsubmit={(e) => {
        e.preventDefault();
        if (j.taken !== null) j.replace = true;
        void go();
      }}
    >
      {#if j.kind === 'new' || j.kind === 'rename' || j.kind === 'newfile' || j.kind === 'link'}
        <label>
          <span>{t.filesDlgName}</span>
          <input type="text" bind:value={j.text} maxlength="255" autocomplete="off" spellcheck="false" data-testid="files-name" />
        </label>
        {#if j.kind === 'link'}
          <label>
            <span>{t.filesLinkTarget}</span>
            <input type="text" bind:value={j.target} maxlength="1024" autocomplete="off" spellcheck="false" data-testid="files-target" />
          </label>
        {/if}
      {:else}
        <p data-testid="files-names">{j.names.length === 1 ? j.names[0] : fmt('filesSelectedCount', { n: String(j.names.length) })}</p>
        {#if j.counted}
          <p class="secondary" data-testid="files-counted">{fmt('filesDlgCount', { entries: String(j.counted.entries), size: sizeOf(j.counted.bytes) })}</p>
          {#if j.kind === 'copy' && j.counted.skipped > 0}<p class="secondary">{fmt('filesDlgCountSkipped', { n: String(j.counted.skipped) })}</p>{/if}
        {:else if !j.error && counts(j)}
          <p class="secondary" role="status">{t.filesDlgCounting}</p>
        {/if}
        {#if j.kind === 'copy' || j.kind === 'move'}<p class="secondary">{fmt('filesDlgTarget', { place: placeText(j.destRoot, j.destPath) })}</p>{/if}
        {#if j.kind === 'delete'}<p class="secondary">{j.permanent ? t.filesDlgPermanent : t.filesDlgToTrash}</p>{/if}
      {/if}
      {#if j.kind === 'pack'}
        <label>
          <span>{t.filesPackName}</span>
          <input type="text" bind:value={j.text} maxlength="255" autocomplete="off" spellcheck="false" data-testid="files-name" />
        </label>
      {/if}
      {#if j.kind === 'chmod'}
        <table class="rights">
          <thead>
            <tr><td></td><th>{t.filesRightRead}</th><th>{t.filesRightWrite}</th><th>{t.filesRightRun}</th></tr>
          </thead>
          <tbody>
            {#each [t.filesRightOwner, t.filesRightGroup, t.filesRightOthers] as who, w (w)}
              <tr>
                <th>{who}</th>
                {#each [t.filesRightRead, t.filesRightWrite, t.filesRightRun] as what, r (r)}
                  {@const bit = (4 >> r) << (6 - 3 * w)}
                  <td><input type="checkbox" aria-label="{who}: {what}" data-testid="right-{w}-{r}" checked={(j.mode & bit) !== 0} onchange={(e) => (j.mode = e.currentTarget.checked ? j.mode | bit : j.mode & ~bit)} /></td>
                {/each}
              </tr>
            {/each}
          </tbody>
        </table>
        <p class="secondary">{t.filesRightNew}</p>
        <p class="secondary">{t.filesRightRunHint}</p>
        {#if j.folders}
          <label class="check">
            <input
              type="checkbox"
              data-testid="files-recursive"
              checked={j.recursive}
              onchange={(e) => {
                j.recursive = e.currentTarget.checked;
                j.counted = null;
                if (j.recursive) void count();
              }}
            />
            <span>{t.filesRightRecursive}</span>
          </label>
        {/if}
      {/if}
      {#if j.taken !== null}<p role="alert" data-testid="files-taken">{fmt(j.names.length > 1 ? 'filesDlgTakenMany' : 'filesDlgTaken', { name: j.taken })}</p>{/if}
      {#if j.error}<p role="alert" class="error">{j.error}</p>{/if}
      <div class="actions">
        <button type="button" onclick={() => (job = null)}>{t.filesDlgCancel}</button>
        <button type="submit" class="primary" class:danger={j.kind === 'delete'} aria-disabled={j.busy || (counts(j) && !j.counted) ? true : undefined} data-testid="files-go">
          {j.taken !== null ? t.filesDlgReplace : j.permanent ? t.filesDlgPermanentBtn : goTexts[j.kind]}
        </button>
      </div>
    </form>
  </Dialog>
{/if}

{#if trash}
  {@const b = trash}
  <Dialog id="files-trash" title={t.filesTrash} wide onclose={() => (trash = null)}>
    <p class="secondary">{placeText(b.root, b.path.split('/')[0] ?? '')}</p>
    {#if b.error}<p role="alert" class="error">{b.error}</p>{/if}
    {#if b.items === null && !b.error}
      <p role="status" class="secondary">{t.filesLoading}</p>
    {:else if b.items && b.items.length === 0}
      <p class="secondary" data-testid="trash-empty">{t.filesTrashNothing}</p>
    {:else if b.items}
      <ul class="trash" data-testid="trash-list">
        {#each b.items as item (item.id)}
          <li>
            <label class="check">
              <input type="checkbox" value={item.id} bind:group={b.chosen} />
              <span class="truncate">{item.name}</span>
              <span class="secondary truncate">{placeText(b.root, item.dir)} · {sizeOf(item.bytes)}</span>
            </label>
          </li>
        {/each}
      </ul>
    {/if}
    {#if b.sure}<p role="alert">{t.filesTrashSure}</p>{/if}
    <div class="actions">
      <button type="button" onclick={() => (trash = null)}>{t.actClose}</button>
      {#if b.items && b.items.length > 0}
        <button type="button" class="danger" data-testid="trash-clear" onclick={() => (b.sure ? void changeTrash({ op: 'trash_empty', root: b.root, path: b.path }) : (b.sure = true))}>{b.sure ? t.filesDlgPermanentBtn : t.filesTrashClear}</button>
        <button type="button" class="primary" data-testid="trash-restore" disabled={b.chosen.length === 0 || b.chosen.length > 64} onclick={() => void changeTrash({ op: 'restore', root: b.root, path: b.path, names: [...b.chosen] })}>{t.filesTrashRestore}</button>
      {/if}
    </div>
  </Dialog>
{/if}

{#if ask}
  {@const q = ask}
  <Dialog id="files-taken" title={t.filesUpload} onclose={() => q.answer('stop')}>
    <p role="alert">{fmt('filesDlgTaken', { name: q.name })}</p>
    <div class="actions">
      <button type="button" onclick={() => q.answer('stop')}>{t.filesDlgCancel}</button>
      <button type="button" onclick={() => q.answer('skip')}>{t.filesSkip}</button>
      <button type="button" class="primary" onclick={() => q.answer('replace')}>{t.filesDlgReplace}</button>
    </div>
  </Dialog>
{/if}

{#if viewed}
  <Dialog id="file" title={viewed.name} wide onclose={() => (viewed = null)}>
    {#if viewed.error}<p role="alert" class="error">{viewed.error}</p>{/if}
    {#if viewed.text !== null}
      <!-- Text only: the content of a file is never markup of this page. -->
      <!-- svelte-ignore a11y_no_noninteractive_tabindex (a scrolling region is reached with the keyboard) -->
      <pre tabindex="0" role="region" aria-label={viewed.name} data-testid="file-text">{viewed.text}</pre>
    {:else if !viewed.error}
      <p role="status" class="secondary">{t.filesLoading}</p>
    {/if}
    <div class="actions">
      <button type="button" onclick={() => (viewed = null)}>{t.actClose}</button>
      <button type="button" class="primary" aria-disabled={downloading ? true : undefined} onclick={() => void download()}>{t.filesDownload}</button>
    </div>
  </Dialog>
{/if}

<style>
  .tools {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .menubar,
  .menus {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-1);
  }

  .menubar {
    gap: var(--space-2);
  }

  .drop {
    position: relative;
  }

  .drop.narrow {
    display: none;
  }

  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--space-1) var(--space-3);
    font-size: var(--text-sm);
  }

  dt {
    color: var(--color-text-secondary);
  }

  dd {
    margin: 0;
    overflow-wrap: anywhere;
  }

  .rights {
    border-collapse: collapse;
    font-size: var(--text-sm);
  }

  .rights th,
  .rights td {
    padding: var(--space-1) var(--space-2);
    text-align: start;
    font-weight: var(--weight-regular);
  }

  .tools kbd {
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
  }

  .hint,
  .notice {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .run {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
    font-size: var(--text-sm);
  }

  .run progress {
    flex: 1;
    min-width: 8rem;
  }

  form {
    display: grid;
    gap: var(--space-3);
  }

  label {
    display: grid;
    gap: var(--space-1);
    font-size: var(--text-sm);
  }

  label.check {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .trash {
    max-height: calc(100vh - 18rem);
    margin: 0;
    padding: 0;
    overflow: auto;
    list-style: none;
  }

  .trash label {
    min-width: 0;
  }

  .files {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
  }

  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2) var(--space-4);
  }

  .switch {
    margin-inline-start: auto;
  }

  .panes.single {
    grid-template-columns: minmax(0, 1fr);
  }

  .slot.off {
    display: none;
  }

  /* The choice of the pane exists only where one pane is shown. */
  .choice {
    display: none;
    gap: var(--space-1);
    min-width: 0;
  }

  .choice.single {
    display: flex;
  }

  .choice button {
    max-width: 10rem;
    font-size: var(--text-sm);
  }

  .choice button[aria-pressed='true'] {
    color: var(--color-accent-subtle-fg);
    background: var(--color-accent-subtle-bg);
    border-color: var(--color-accent);
    font-weight: var(--weight-semibold);
  }

  .panes {
    container: panes / inline-size;
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--grid-gap);
  }

  /* Both panes are as tall as the window leaves room for; each listing scrolls on its own. */
  .slot {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    height: max(20rem, calc(100vh - 14rem));
  }

  @media (max-width: 47.999rem) {
    .menus.wide {
      display: none;
    }

    .drop.narrow {
      display: block;
    }

    .choice {
      display: flex;
    }

    .panes {
      grid-template-columns: minmax(0, 1fr);
    }

    .slot {
      height: max(20rem, calc(100vh - 24rem));
    }

    .away {
      display: none;
    }
  }

  pre {
    max-height: calc(100vh - 14rem);
    margin: 0;
    padding: var(--space-3);
    overflow: auto;
    font-family: var(--font-mono);
    font-size: var(--text-sm);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    background: var(--color-surface-muted);
    border-radius: var(--radius-md);
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: var(--space-2);
  }

  .error {
    color: var(--color-warning-fg);
  }

  .secondary {
    color: var(--color-text-secondary);
  }
</style>
