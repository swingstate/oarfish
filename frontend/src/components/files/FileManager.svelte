<script lang="ts">
  import { onDestroy, onMount, tick } from 'svelte';
  import { ensureAdmin } from '../../lib/admin.svelte';
  import { adminIsOpen } from '../../lib/adminState.svelte';
  import { cancelChange, fetchChange, fetchListing, fetchText, filesErrorText, joinPath, noFilter, passes, prepareUpload, sendChange, sendUpload, shareAt, startDownload, usedText, usersText, type ChangeBody, type ChangeState, type FileEntry, type Place } from '../../lib/files.svelte';
  import { fetchMounts, type Mounts } from '../../lib/fileStorage';
  import { formatBytes } from '../../lib/format';
  import { fmt, t } from '../../lib/i18n';
  import { counts, type ChangeKind, type Job, type Trash } from '../../lib/fileJobs';
  import { grouped, type MenuEntry } from '../../lib/menu';
  import type { Share } from '../../lib/shares';
  import Dialog from '../Dialog.svelte';
  import FilePane from '../FilePane.svelte';
  import Icon from '../Icon.svelte';
  import MenuList from '../MenuList.svelte';
  import TextEditor from '../TextEditor.svelte';
  import ChangeDialog from './ChangeDialog.svelte';
  import FileDetails from './FileDetails.svelte';
  import FilterPanel from './FilterPanel.svelte';
  import TrashDialog from './TrashDialog.svelte';

  // The file manager of the page Dateien (ADR 0017, F2, F3 and A4; docs/UI.md,
  // "Files page"): two panes, the tools above them and the details beside them.
  // Reading needs the session. Changing needs the administration mode: without
  // it the page shows one button that unlocks it, and no control that changes
  // anything. A change that is big is counted first and confirmed with its
  // numbers; it then runs on the hardware and the page follows it.
  interface Props {
    shares: Share[];
    /** Opens the dialog that connects a share. */
    onconnect: () => void;
    /** Shows the tab of the shares. */
    onshares: () => void;
  }
  let { shares, onconnect, onshares }: Props = $props();

  const panes = [0, 1] as const;
  let active = $state<0 | 1>(0);
  let hidden = $state(false);
  let labels = $state(['', '']);
  let mounts = $state<Mounts | null>(null);
  onMount(async () => {
    mounts = await fetchMounts();
  });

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

  function begin(kind: ChangeKind): void {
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
    if (['rename', 'move', 'delete'].includes(kind) && here.entries.some((e) => e.used)) {
      notice = here.entries.length === 1 ? usedText(here.entries[0]!) : t['filesErr.files_in_use'];
      return;
    }
    job = {
      kind, root: here.root, path: here.path, names: here.names, destRoot: other.root ?? '', destPath: other.path,
      counted: null, text: kind === 'rename' ? (here.names[0] ?? '') : kind === 'pack' ? (here.names[0] ?? '') + '.zip' : '', replace: false, permanent: false, error: null, busy: false, taken: null,
      target: '', mode: here.entries.some((e) => e.kind === 'directory') ? 0o755 : 0o644, folders: here.entries.some((e) => e.kind === 'directory'), recursive: false,
    };
    if (counts(job)) void count();
  }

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
  let tiles = $state(false);
  // Closed at first: the page starts with the two panes alone.
  let details = $state(false);
  let filter = $state(noFilter());
  let filterOpen = $state(false);
  let selecting = $state(false);
  // One function for both panes; null while nothing narrows the entries.
  const criteria = $derived([filter.kind, filter.size, filter.time].filter((x) => x !== '').length);
  const match = $derived.by(() => {
    const f = { ...filter };
    return criteria === 0 && f.text.trim() === '' ? null : (e: FileEntry) => passes(e, f);
  });
  const marks = $derived(paneRefs[active]?.marks() ?? []);
  const connected = $derived(shares.filter((s) => s.mounted && s.reachable).length);

  let sort = $state<'name' | 'size' | 'time'>('name');
  let showSize = $state(true);
  let showTime = $state(true);
  let single = $state(false);
  let menu = $state<{ id: 'all' | 'row'; label: string; entries: MenuEntry[]; at: { x: number; y: number }; from: HTMLElement | null } | null>(null);

  // ---- details (A4) -----------------------------------------------------------
  /** The entry that was asked for; it counts only while its pane shows its folder. */
  let asked = $state<{ pane: 0 | 1; root: string; path: string; name: string } | null>(null);
  let inside = $state<{ entries: number; bytes: number } | 'counting' | { error: string } | null>(null);
  let detailsRef: HTMLElement | undefined = $state();
  const here = $derived<Place>(paneRefs[active]?.where() ?? { root: null, path: '' });
  const shown = $derived.by<FileEntry | null>(() => {
    if (!asked || asked.pane !== active || asked.root !== here.root || asked.path !== here.path) return null;
    return paneRefs[active]?.find(asked.name) ?? null;
  });

  async function showDetails(entry: FileEntry): Promise<void> {
    const at = paneRefs[active]!.where();
    if (at.root === null) return;
    asked = { pane: active, root: at.root, path: at.path, name: entry.name };
    inside = null;
    details = true;
    // Where the details stand below the panes they are brought into view.
    await tick();
    detailsRef?.scrollIntoView?.({ block: 'nearest' });
  }

  function info(entry: FileEntry, pane: 0 | 1): void {
    active = pane;
    void showDetails(entry);
  }

  /** What a folder holds is counted only when somebody asks. */
  async function countInside(): Promise<void> {
    const mine = asked;
    if (!mine) return;
    inside = 'counting';
    const r = await sendChange({ op: 'count', root: mine.root, path: mine.path, names: [mine.name] });
    if (asked !== mine) return;
    inside = r.ok ? { entries: r.value.entries, bytes: r.value.bytes } : { error: filesErrorText(r.code, r.retryAfter) };
  }

  /** The functions of the entry in the details: they are about it alone, whatever is marked. */
  const detailActions = $derived(shown ? entryActions([shown]).filter((a) => !('id' in a && a.id === 'properties')) : []);
  function runDetail(run: () => void): void {
    if (shown && paneRefs[active]!.pointAt(shown.name)) run();
  }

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

  const item = (id: string, label: string, run: () => void, extra: { key?: string; checked?: boolean } = {}): MenuEntry => ({ id, label, run, ...extra });

  /** What can be done with these entries; what does not work is not there. */
  function entryActions(entries: FileEntry[]): MenuEntry[] {
    const one = entries.length === 1 ? entries[0]! : null;
    const file = one?.kind === 'file';
    const write = mayChange && !busy;
    // What a container uses stays where it is; the last line says why.
    const used = entries.some((e) => e.used);
    return [
      ...(file ? [item('view', t.filesView, viewCurrent, { key: 'F3' }), item('download', t.filesDownload, () => void downloadCurrent())] : []),
      ...(one ? [item('properties', t.filesDetails, () => void showDetails(one))] : []),
      ...(write && file ? [item('edit', t.filesEdit, edit, { key: 'F4' })] : []),
      ...(write && entries.length > 0
        ? [
            ...(one && !used ? [item('rename', t.filesFnRename, () => begin('rename'), { key: 'F2' })] : []),
            item('copy', t.filesFnCopy, () => begin('copy'), { key: 'F5' }),
            ...(used ? [] : [item('move', t.filesFnMove, () => begin('move'), { key: 'F6' })]),
            item('pack', t.filesPack, () => begin('pack')),
            ...(file && /\.(zip|tar|tar\.gz|tgz)$/i.test(one.name) ? [item('unpack', t.filesUnpack, () => begin('unpack'))] : []),
            item('chmod', t.filesRights, () => begin('chmod')),
            used ? { head: fmt('filesUsed', { apps: usersText(entries) }) } : item('delete', t.filesFnDelete, () => begin('delete'), { key: 'F8' }),
          ]
        : []),
    ];
  }

  /** Everything that has no button of its own, and with F9 the functions of the entry too. */
  function pageActions(withEntry: boolean): MenuEntry[] {
    const pane = paneRefs[active]!;
    const inFolder = pane.where().root !== null;
    const write = mayChange && !busy && inFolder;
    return grouped([
      { title: t.filesMenuFile, entries: withEntry ? entryActions(pane.selection().entries) : [] },
      {
        title: t.filesMenuNew,
        entries: write
          ? [
              ...(withEntry ? [item('new', t.filesFnNew, () => begin('new'), { key: 'F7' }), item('upload', t.filesUpload, () => chooser?.click())] : []),
              item('newfile', t.filesNewFile, () => begin('newfile')),
              item('link', t.filesLink, () => begin('link')),
            ]
          : [],
      },
      { title: t.filesMenuSelection, entries: inFolder ? [item('select-all', t.filesSelectAll, () => pane.selectAll()), item('invert', t.filesInvert, () => pane.invert())] : [] },
      {
        title: t.filesMenuView,
        entries: [
          item('hidden', t.filesHidden, () => (hidden = !hidden), { checked: hidden }),
          item('sort-name', t.filesSortName, () => (sort = 'name'), { checked: sort === 'name' }),
          item('sort-size', t.filesBySize, () => (sort = 'size'), { checked: sort === 'size' }),
          item('sort-time', t.filesByTime, () => (sort = 'time'), { checked: sort === 'time' }),
          item('col-size', t.filesColumnSize, () => (showSize = !showSize), { checked: showSize }),
          item('col-time', t.filesColumnTime, () => (showTime = !showTime), { checked: showTime }),
          item('single', t.filesSinglePane, () => (single = !single), { checked: single }),
        ],
      },
      {
        title: t.filesMenuGo,
        entries: [
          ...(inFolder ? [item('up', t.filesUp, () => pane.goUp()), item('roots', t.filesRoots, () => pane.goRoots())] : []),
          item('other', t.filesOtherPane, () => (active = other())),
          item('refresh', t.filesRefresh, () => void Promise.all(paneRefs.map((r) => r?.reload()))),
        ],
      },
    ]);
  }

  function openMenu(id: 'all' | 'row', at: { x: number; y: number }, withEntry = true): void {
    if (menu?.id === 'all' && id === 'all') {
      menu = null;
      return;
    }
    const from = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const entries = id === 'row' ? entryActions(paneRefs[active]!.selection().entries) : pageActions(withEntry);
    menu = { id, label: id === 'row' ? t.filesActions : t.filesMenu, entries, at, from };
  }

  /** Below the button that opens a list; the list moves inside the window by itself. */
  function below(event: MouseEvent): { x: number; y: number } {
    const box = (event.currentTarget as HTMLElement).getBoundingClientRect();
    return { x: box.left, y: box.bottom };
  }

  function toggleSelecting(): void {
    selecting = !selecting;
    if (!selecting) for (const p of paneRefs) p?.clear();
  }

  function selectVisible(): void {
    notice = null;
    if (here.root === null) notice = t.filesOpenFirst;
    else {
      selecting = true;
      paneRefs[active]!.selectAll();
    }
  }

  /** Shows a place in the active pane. */
  export function show(to: Place): void {
    paneRefs[active]!.goTo(to);
  }

  function closeMenu(back: boolean): void {
    const from = menu?.from;
    menu = null;
    if (back) from?.focus();
  }

  /** The function keys work where the cursor is in a pane. */
  function onKeys(event: KeyboardEvent): void {
    if (job || editing || menu || trash || viewed || event.altKey || event.ctrlKey || event.metaKey) return;
    if (!(event.target instanceof HTMLElement) || !event.target.closest('[role="grid"]')) return;
    if (event.key === 'F4' && mayChange && !busy) {
      event.preventDefault();
      edit();
      return;
    }
    if (event.key === 'F3' || event.key === 'F9') {
      event.preventDefault();
      if (event.key === 'F3') viewCurrent();
      else openMenu('all', { x: 8, y: 8 });
      return;
    }
    const kinds: Record<string, ChangeKind> = { F2: 'rename', F5: 'copy', F6: 'move', F7: 'new', F8: 'delete' };
    const kind = kinds[event.key];
    if (kind === undefined || !mayChange || busy) return;
    event.preventDefault();
    begin(kind);
  }

  const sizeOf = (n: number): string => formatBytes(n) ?? '';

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

<svelte:window onkeydown={onKeys} />

<section class="card" aria-label={t.filesTabManager} data-testid="files-page">
  <div class="line">
    <div class="tools" role="toolbar" aria-label={t.filesToolbar}>
      {#if mayChange}
        <button type="button" data-testid="fn-new" onclick={() => begin('new')} disabled={busy}><Icon name="foldernew" />{t.filesFnNew}</button>
        <button type="button" data-testid="fn-upload" onclick={() => chooser?.click()} disabled={busy}><Icon name="upload" />{t.filesUpload}</button>
      {:else}
        <button type="button" data-testid="unlock" title={t.filesReadOnlyHint} onclick={() => void unlock()}><Icon name="lock" />{t.filesUnlock}</button>
      {/if}
      <button type="button" data-testid="fn-connect" onclick={onconnect}><Icon name="connect" />{t.sharesAdd}</button>
      {#if mayChange}
        <button type="button" data-testid="fn-copy" onclick={() => begin('copy')} disabled={busy}><Icon name="copy" />{t.filesFnCopy}</button>
        <button type="button" data-testid="fn-move" onclick={() => begin('move')} disabled={busy}><Icon name="move" />{t.filesFnMove}</button>
        <input type="file" multiple hidden bind:this={chooser} onchange={chosen} data-testid="files-chooser" />
      {/if}
    </div>
    <div class="tools end">
      <div class="views" role="group" aria-label={t.filesMenuView}>
        <button type="button" aria-pressed={details} data-testid="details-toggle" onclick={() => (details = !details)}><Icon name="info" />{t.filesDetails}</button>
        <button type="button" class="only-icon" aria-pressed={!tiles} title={t.filesViewList} aria-label={t.filesViewList} data-testid="view-list" onclick={() => (tiles = false)}><Icon name="list" /></button>
        <button type="button" class="only-icon" aria-pressed={tiles} title={t.filesViewTiles} aria-label={t.filesViewTiles} data-testid="view-tiles" onclick={() => (tiles = true)}><Icon name="apps" /></button>
      </div>
      <label class="search">
        <Icon name="search" />
        <input type="search" bind:value={filter.text} aria-label={t.filesSearchBoth} placeholder={t.filesSearch} autocomplete="off" data-testid="files-search" />
      </label>
    </div>
  </div>

  <div class="line second">
    <div class="tools">
      <button type="button" aria-pressed={selecting} data-testid="select-mode" onclick={toggleSelecting}><Icon name="select" />{selecting ? t.filesSelectDone : t.filesSelect}</button>
      <button type="button" data-testid="select-visible" onclick={selectVisible}>{t.filesSelectVisible}</button>
      <span class="hint" role="status" data-testid="selection-text">{marks.length === 0 ? t.filesSelectNone : fmt('filesSelectedCount', { n: String(marks.length) })}</span>
    </div>
    <div class="tools end">
      <button type="button" aria-expanded={filterOpen} aria-controls="files-filter" class:on={criteria > 0} data-testid="filter-toggle" onclick={() => (filterOpen = !filterOpen)}><Icon name="filter" />{criteria > 0 ? fmt('filesFilterCount', { n: String(criteria) }) : t.filesFilter}</button>
      {#if shares.length > 0}
        <button type="button" class:on={connected > 0} data-testid="shares-state" title={t.filesTabShares} onclick={onshares}><Icon name="network" />{fmt('filesConnected', { n: String(connected), total: String(shares.length) })}</button>
      {/if}
      <button type="button" data-testid="open-trash" onclick={() => void openTrash()} disabled={busy}><Icon name="trash" />{t.filesTrash}</button>
      <button type="button" aria-haspopup="menu" aria-expanded={menu?.id === 'all'} data-testid="menu-more" onclick={(e) => openMenu('all', below(e), false)}><Icon name="more" />{t.filesMoreMenu}</button>
    </div>
  </div>

  {#if marks.length > 0}
    <div class="strip" role="toolbar" aria-label={t.filesMenuSelection} data-testid="bulk-bar">
      <strong>{fmt('filesSelectedCount', { n: String(marks.length) })}</strong>
      {#if marks.length === 1 && marks[0]?.kind === 'file'}<button type="button" data-testid="bulk-download" onclick={() => void downloadCurrent()}>{t.filesDownload}</button>{/if}
      {#if mayChange}
        <button type="button" data-testid="bulk-copy" onclick={() => begin('copy')} disabled={busy}>{t.filesFnCopy}</button>
        {#if marks.some((e) => e.used)}
          <span class="hint" data-testid="bulk-used">{fmt('filesUsed', { apps: usersText(marks) })}</span>
        {:else}
          <button type="button" data-testid="bulk-move" onclick={() => begin('move')} disabled={busy}>{t.filesFnMove}</button>
          <button type="button" class="warn" data-testid="bulk-delete" onclick={() => begin('delete')} disabled={busy}>{t.filesFnDelete}</button>
        {/if}
      {/if}
      <button type="button" data-testid="bulk-clear" onclick={() => paneRefs[active]!.clear()}>{t.filesSelectClear}</button>
    </div>
  {/if}
  {#if filterOpen}<FilterPanel id="files-filter" bind:filter />{/if}

  {#if notice}<p class="hint" role="status" data-testid="files-notice">{notice}</p>{/if}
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

  <div class="frame">
    <div class="choice" class:single role="group" aria-label={t.filesPaneChoice}>
      {#each panes as p (p)}
        <button type="button" class="truncate" aria-pressed={active === p} onclick={() => (active = p)}>{p + 1}: {labels[p]}</button>
      {/each}
    </div>
    <div class="panes" class:single class:details>
      {#each panes as p (p)}
        <!-- svelte-ignore a11y_no_static_element_interactions (dropping is a second way; the buttons do the same) -->
        <div class="slot" class:away={active !== p} class:off={single && active !== p} data-testid="slot-{p + 1}" ondragover={(e) => dragOver(e, p)} ondrop={(e) => drop(e, p)}>
          <FilePane
            bind:this={paneRefs[p]}
            pane={p}
            active={active === p}
            {hidden}
            onhidden={() => (hidden = true)}
            {shares}
            {mounts}
            {sort}
            {showSize}
            {showTime}
            {match}
            {selecting}
            view={tiles ? 'tiles' : 'list'}
            detail={details && active === p ? (shown?.name ?? null) : null}
            onactive={() => (active = p)}
            onview={(root, path, e) => void view(root, path, e)}
            onplace={(l) => (labels[p] = l)}
            oninfo={(e) => info(e, p)}
            oncontext={(at) => openMenu('row', at)}
            drag={mayChange && !busy ? (on) => (dragFrom = on ? p : null) : undefined}
          />
        </div>
      {/each}
      {#if details}
        <div class="aside" bind:this={detailsRef}>
          <FileDetails place={here} share={shareAt(here, shares)} entry={shown} summary={paneRefs[active]?.summary()} actions={detailActions} {inside} oncount={() => void countInside()} onrun={runDetail} onclose={() => (details = false)} />
        </div>
      {/if}
    </div>
  </div>
</section>

{#if menu}
  <MenuList label={menu.label} entries={menu.entries} at={menu.at} onclose={closeMenu} />
{/if}

{#if editing}
  <TextEditor root={editing.root} path={editing.path} name={editing.name} size={editing.size} mtime={editing.mtime} onclose={edited} />
{/if}
{#if job}<ChangeDialog bind:job={() => job!, (v) => (job = v)} oncount={() => void count()} ongo={() => void go()} onclose={() => (job = null)} />{/if}
{#if trash}<TrashDialog bind:trash={() => trash!, (v) => (trash = v)} onchange={(b) => void changeTrash(b)} onclose={() => (trash = null)} />{/if}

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
  .card {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-3);
    padding: var(--space-3);
    background: var(--color-surface);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-card);
  }

  .line,
  .tools,
  .strip {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .line {
    justify-content: space-between;
  }

  .second {
    padding-top: var(--space-3);
    border-top: 1px solid var(--color-border);
  }

  .card :is(.tools, .strip, .views) > button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: var(--space-1);
    padding-inline: 0.625rem;
    white-space: nowrap;
  }

  .views > .only-icon {
    width: 2rem;
    padding: 0;
  }

  .views {
    display: flex;
    gap: 2px;
    padding: 2px;
    background: var(--color-surface-soft);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
  }

  .views button {
    min-height: 1.75rem;
    background: transparent;
    border-color: transparent;
  }

  .views button[aria-pressed='true'],
  .tools button[aria-pressed='true'],
  .tools button.on {
    color: var(--color-accent-subtle-fg);
    background: var(--color-accent-subtle-bg);
    border-color: var(--color-accent);
  }

  .search {
    position: relative;
    display: flex;
    align-items: center;
    color: var(--color-text-secondary);
  }

  .search :global(.icon) {
    position: absolute;
    inset-inline-start: var(--space-2);
    pointer-events: none;
  }

  .search input {
    width: 8.5rem;
    min-height: 2rem;
    padding-inline-start: 2rem;
    font-size: var(--text-sm);
    border-color: var(--color-border-strong);
  }

  .strip {
    padding: var(--space-2) var(--space-3);
    font-size: var(--text-sm);
    background: var(--color-accent-subtle-bg);
    border-radius: var(--radius-md);
  }

  .strip strong {
    margin-inline-end: auto;
    color: var(--color-accent-subtle-fg);
  }

  .warn {
    color: var(--color-critical-fg);
  }

  .hint {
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

  .frame {
    container: panes / inline-size;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
  }

  /* Both panes are as tall as the window leaves room for; each listing scrolls on its own. */
  .panes {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    gap: var(--space-2);
  }

  .slot {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    height: clamp(20rem, 100vh - 17rem, 40rem);
  }

  .aside {
    grid-column: 1 / -1;
    min-width: 0;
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

  /* Wide enough for the details beside the panes. */
  @container panes (min-width: 55rem) {
    .panes.details {
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) minmax(15rem, 0.72fr);
    }

    .panes.details.single {
      grid-template-columns: minmax(0, 1fr) minmax(15rem, 0.4fr);
    }

    .panes .aside {
      grid-column: auto;
      height: clamp(20rem, 100vh - 17rem, 40rem);
    }
  }

  @container panes (max-width: 40rem) {
    .choice {
      display: flex;
    }

    .panes {
      grid-template-columns: minmax(0, 1fr);
    }

    .away {
      display: none;
    }
  }


  /* Phone: touch targets of at least 44 CSS px, and 1rem text in the search
     field so that iOS does not zoom the page on focus (tokens.css). */
  @media (max-width: 39.999rem) {
    .views > .only-icon {
      width: var(--target-touch);
      min-height: var(--target-touch);
    }

    .views button {
      min-height: var(--target-touch);
    }

    .search input {
      min-height: var(--target-touch);
      font-size: 1rem;
    }
  }

  /* Phone (D-C174). */
  @media (max-width: 39.999rem) {
    /* The tools are one row each that slides sideways, not a wall of buttons. */
    .line,
    .tools {
      flex-wrap: nowrap;
      min-width: 0;
    }

    .line {
      flex-direction: column;
      align-items: stretch;
    }

    .tools {
      overflow-x: auto;
      scrollbar-width: none;
    }

    .tools > * {
      flex: none;
    }

    .card {
      padding: var(--space-2);
    }

    .tools [data-testid='selection-text'] {
      display: none;
    }
  }
</style>
