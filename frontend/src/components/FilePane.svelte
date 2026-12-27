<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { formatBytes } from '../lib/format';
  import { dayText, fetchListing, fetchRoots, fileIcon, filesErrorText, footText, joinPath, keepPlace, parentOf, placeOf, rootDir, rootLabel, shareAt, sorted, timeText, type FileEntry, type Place } from '../lib/files.svelte';
  import { fmt, msg, t } from '../lib/i18n';
  import { storageOf, type Mounts } from '../lib/fileStorage';
  import type { IconName } from '../lib/icons';
  import type { Share } from '../lib/shares';
  import Badge from './Badge.svelte';
  import Icon from './Icon.svelte';

  // One pane of the page Dateien (ADR 0017 R1.5, A4): the choice of the place, a
  // path line, the entries as a list or as tiles, and a foot line. The entries
  // are a grid with one tab stop: the arrow keys move in it, Enter opens,
  // Backspace goes one level up, Tab leaves it for the other pane.
  interface Props {
    pane: 0 | 1;
    active: boolean;
    hidden: boolean;
    /** Hidden entries are asked for. */
    onhidden?: () => void;
    onactive: () => void;
    onview: (root: string, path: string, entry: FileEntry) => void;
    /** Where the pane is, for the choice of the pane in a narrow window. */
    onplace: (label: string) => void;
    /** Entries can be dragged to the other pane; told when a drag starts and ends. */
    drag?: (on: boolean) => void;
    /** Order of the entries; folders stay first. */
    sort?: 'name' | 'size' | 'time';
    showSize?: boolean;
    showTime?: boolean;
    view?: 'list' | 'tiles';
    /** Narrows the loaded entries (search and filter of the page); null shows all. */
    match?: ((e: FileEntry) => boolean) | null;
    /** Selection mode: a press on an entry marks it. */
    selecting?: boolean;
    /** The network shares, for the choice of the place and the state of the connection. */
    shares?: Share[];
    /** The mounted file systems, to say which storage a folder lies on; null while unknown. */
    mounts?: Mounts | null;
    /** The entry the details show. */
    detail?: string | null;
    /** The details of an entry are asked for. */
    oninfo?: (entry: FileEntry) => void;
    /** The menu of a row is asked for, at this place in the window. */
    oncontext?: (at: { x: number; y: number }) => void;
  }
  let { pane, active, hidden, onhidden, onactive, onview, onplace, drag, sort = 'name', showSize = true, showTime = true, view = 'list', match = null, selecting = false, shares = [], mounts = null, detail = null, oninfo, oncontext }: Props = $props();

  interface Row {
    key: string;
    name: string;
    note?: string;
    icon: IconName;
    /** Where the row leads. */
    to?: Place;
    entry?: FileEntry;
  }

  // The position is read once: the pane owns it while it is shown.
  // svelte-ignore state_referenced_locally
  let place = $state<Place>(placeOf(pane));
  let roots = $state<string[]>([]);
  let entries = $state<FileEntry[]>([]);
  let leftOut = $state(0);
  let more = $state(false);
  let after = '';
  let loading = $state(true);
  let error = $state<string | null>(null);
  let total = $state(0);
  let row = $state(0);
  let col = $state(0);
  let grid: HTMLElement | undefined = $state();
  // The marked entries by name (F3). They go with the folder that is left.
  let marked = $state<string[]>([]);
  // Where a range with Shift starts.
  let anchor = '';
  let press: ReturnType<typeof setTimeout> | undefined;
  // Only the newest request may change the pane.
  let turn = 0;

  const rows = $derived.by<Row[]>(() => {
    const { root, path } = place;
    if (root === null) return roots.map((id) => ({ key: id, name: rootLabel(id), note: rootDir(id), icon: 'folder', to: { root: id, path: '' } }));
    const found = sorted(entries).filter((e) => match === null || match(e));
    // Largest and newest first; the order by name stays among equals.
    const by = (e: FileEntry): number => (sort === 'size' ? (e.kind === 'file' ? e.size : 0) : Date.parse(String(e.mtime)) || Number(e.mtime) || 0);
    if (sort !== 'name') found.sort((a, b) => Number(b.kind === 'directory') - Number(a.kind === 'directory') || by(b) - by(a));
    const list = found.map<Row>((e) => ({ key: '/' + e.name, name: e.name, icon: fileIcon(e), entry: e, to: e.kind === 'directory' ? { root, path: joinPath(path, e.name) } : undefined }));
    return [{ key: '..', name: t.filesUp, icon: 'up', to: parentOf(place) }, ...list];
  });

  /** The path line: the root and each folder below it; empty at the list of the roots. */
  const crumbs = $derived.by<{ label: string; to: Place }[]>(() => {
    const out: { label: string; to: Place }[] = [];
    if (place.root === null) return out;
    out.push({ label: rootDir(place.root), to: { root: place.root, path: '' } });
    let at = '';
    for (const name of place.path === '' ? [] : place.path.split('/')) {
      at = joinPath(at, name);
      out.push({ label: name, to: { root: place.root, path: at } });
    }
    return out;
  });
  const here = $derived(crumbs.at(-1)?.label ?? t.filesRoots);
  $effect(() => onplace(here));

  // Another order or filter puts other entries under the cursor: it goes to the top.
  $effect(() => {
    void [sort, match];
    row = 0;
    col = 0;
  });

  /** Shows a place. from is the name the focus goes to when it is there: the folder one came from. */
  async function open(to: Place, options: { focus?: boolean; from?: string } = {}): Promise<void> {
    const mine = ++turn;
    loading = true;
    error = null;
    const answer = to.root === null ? await fetchRoots() : await fetchListing(to.root, to.path, '', hidden);
    if (mine !== turn) return;
    loading = false;
    place = to;
    keepPlace(pane, to);
    entries = [];
    leftOut = 0;
    total = 0;
    more = false;
    marked = [];
    anchor = '';
    if (!answer.ok) error = filesErrorText(answer.code, answer.retryAfter);
    else if (Array.isArray(answer.value)) roots = answer.value;
    else {
      entries = answer.value.entries;
      leftOut = answer.value.left_out;
      total = answer.value.total;
      more = answer.value.more;
      after = entries.at(-1)?.name ?? '';
    }
    col = 0;
    row = Math.max(0, options.from === undefined ? 0 : rows.findIndex((r) => r.key === options.from));
    if (options.focus) await focusCell();
  }

  async function loadMore(): Promise<void> {
    if (place.root === null) return;
    const mine = ++turn;
    loading = true;
    error = null;
    const answer = await fetchListing(place.root, place.path, after, hidden);
    if (mine !== turn) return;
    loading = false;
    if (!answer.ok) {
      error = filesErrorText(answer.code, answer.retryAfter);
      return;
    }
    const known = new Set(entries.map((e) => e.name));
    const current = rows[row]?.key;
    entries = [...entries, ...answer.value.entries.filter((e) => !known.has(e.name))];
    more = answer.value.more && answer.value.entries.length > 0;
    after = answer.value.entries.at(-1)?.name ?? after;
    row = Math.max(0, rows.findIndex((r) => r.key === current));
    // The button goes away with the last page; the focus stays in the pane.
    if (!more) await focusCell();
  }

  const markedShown = $derived.by<string[]>(() => {
    const shown = new Set(rows.flatMap((r) => (r.entry ? [r.entry.name] : [])));
    return marked.filter((n) => shown.has(n));
  });
  const folders = $derived(entries.filter((e) => e.kind === 'directory').length);

  /** The marked entries that are shown. */
  export function marks(): FileEntry[] {
    return entries.filter((e) => markedShown.includes(e.name));
  }

  export function clear(): void {
    marked = [];
  }

  /** What is loaded of the folder, and whether that is all. */
  export function summary(): { folders: number; loaded: number; total: number; more: boolean } {
    return { folders, loaded: entries.length, total, more };
  }

  /** The entry with this name, as the folder has it now. */
  export function find(name: string): FileEntry | undefined {
    return entries.find((e) => e.name === name);
  }

  /** Puts the cursor on one entry and drops the marks: what follows is about this entry alone. */
  export function pointAt(name: string): boolean {
    const at = rows.findIndex((r) => r.entry?.name === name);
    if (at < 0) return false;
    marked = [];
    row = at;
    col = 0;
    return true;
  }

  /** Where the pane is, and which entries are marked (or the one the cursor is on). */
  export function selection(): { root: string | null; path: string; names: string[]; entries: FileEntry[] } {
    // What the filter hides is never acted on, marked or not.
    const chosen = markedShown;
    const names = chosen.length > 0 ? chosen : rows[row]?.entry ? [rows[row]!.entry!.name] : [];
    return { root: place.root, path: place.path, names, entries: entries.filter((e) => names.includes(e.name)) };
  }

  export function where(): Place {
    return place;
  }

  /** The entry the cursor is on. */
  export function current(): FileEntry | undefined {
    return rows[row]?.entry;
  }

  export function selectAll(): void {
    marked = rows.flatMap((r) => (r.entry ? [r.entry.name] : []));
  }

  export function invert(): void {
    marked = rows.flatMap((r) => (r.entry && !marked.includes(r.entry.name) ? [r.entry.name] : []));
  }

  export function goUp(): void {
    if (place.root !== null) void open(parentOf(place), { focus: true, from: keyAbove() });
  }

  export function goTo(to: Place, focus = true): void {
    void open(to, { focus });
  }

  export function goRoots(): void {
    void open({ root: null, path: '' }, { focus: true });
  }

  /** Marks everything between the last chosen row and this one. */
  function range(to: number): void {
    const from = Math.max(0, rows.findIndex((r) => r.key === '/' + anchor));
    const names = rows.slice(Math.min(from, to), Math.max(from, to) + 1).flatMap((r) => (r.entry ? [r.entry.name] : []));
    marked = [...new Set([...marked, ...names])];
  }

  function context(i: number, at: { x: number; y: number }): void {
    const e = rows[i]?.entry;
    if (!e || !oncontext) return;
    row = i;
    col = 0;
    // The menu works on the marked entries if this row is one of them.
    if (!marked.includes(e.name)) marked = [];
    // The focus comes back here when the menu closes, and with it the cursor:
    // not every browser moves it on a press.
    grid?.querySelector<HTMLElement>(`[data-row="${i}"]`)?.focus();
    onactive();
    oncontext(at);
  }

  const share = $derived(shareAt(place, shares));
  const storage = $derived(share ? null : storageOf(place, mounts));
  /** The places a pane can open directly: the fixed folders and the connected shares. */
  const choice = $derived(place.root === null ? '' : share ? 'share:' + share.name : 'root:' + place.root);

  async function choose(event: Event & { currentTarget: HTMLSelectElement }): Promise<void> {
    const value = event.currentTarget.value;
    const [what, id] = [value.slice(0, value.indexOf(':')), value.slice(value.indexOf(':') + 1)];
    onactive();
    await open(what === 'share' ? { root: 'mnt', path: id } : { root: id || null, path: '' });
  }

  // The choice needs the fixed folders also when the pane starts inside one.
  let fixed = $state<string[]>([]);
  onMount(async () => {
    const r = await fetchRoots();
    if (r.ok) fixed = r.value;
  });

  /** Reads the folder again; the marks are dropped. */
  export async function reload(): Promise<void> {
    await open(place);
  }

  function toggle(name: string): void {
    marked = marked.includes(name) ? marked.filter((n) => n !== name) : [...marked, name];
  }

  function activate(r: Row, event?: MouseEvent, i = 0): void {
    if (r.entry && event && (selecting || event.shiftKey || event.ctrlKey || event.metaKey)) {
      if (event.shiftKey) range(i);
      else toggle(r.entry.name);
      anchor = r.entry.name;
      return;
    }
    if (r.to) void open(r.to, { focus: true, from: r.key === '..' ? keyAbove() : undefined });
    else if (r.entry?.kind === 'file' && place.root !== null) onview(place.root, joinPath(place.path, r.entry.name), r.entry);
  }

  /** The row that stands for this place in the place above. */
  const keyAbove = (): string => (place.path === '' ? (place.root ?? '') : '/' + place.path.slice(place.path.lastIndexOf('/') + 1));

  async function focusCell(): Promise<void> {
    await tick();
    const cells = grid?.querySelectorAll<HTMLElement>(`[data-row="${row}"]`);
    cells?.[Math.min(col, cells.length - 1)]?.focus();
  }

  /** Entries beside each other: one in the list, the columns of the tiles. */
  function columns(): number {
    if (view === 'list' || !grid) return 1;
    return Math.max(1, getComputedStyle(grid).gridTemplateColumns.split(' ').filter((c) => c.endsWith('px')).length);
  }

  function onKey(event: KeyboardEvent): void {
    if (event.altKey || event.ctrlKey || event.metaKey) return;
    const last = rows.length - 1;
    const step = columns();
    // The way up has a line of its own above the tiles.
    const first = rows[0]?.key === '..' ? 1 : 0;
    const tiles = view === 'tiles';
    const moves: Record<string, () => void> = {
      ArrowDown: () => (row = Math.min(last, row < first ? first : row + step)),
      ArrowUp: () => (row = row - step < first ? (row < first + step ? 0 : first) : row - step),
      PageDown: () => (row = Math.min(last, row + 10)),
      PageUp: () => (row = Math.max(0, row - 10)),
      Home: () => (row = 0),
      End: () => (row = last),
      ArrowRight: () => (tiles ? (row = Math.min(last, row + 1)) : (col = rows[row]?.entry ? Math.min(2, col + 1) : 0)),
      ArrowLeft: () => (tiles ? (row = Math.max(0, row - 1)) : (col = Math.max(0, col - 1))),
    };
    if (event.key === 'Backspace') {
      if (place.root === null) return;
      event.preventDefault();
      void open(parentOf(place), { focus: true, from: keyAbove() });
      return;
    }
    if ((event.key === ' ' || event.key === 'Insert') && rows[row]?.entry) {
      event.preventDefault();
      toggle(rows[row]!.entry!.name);
      if (event.key === 'Insert') {
        row = Math.min(last, row + 1);
        void focusCell();
      }
      return;
    }
    if (!Object.hasOwn(moves, event.key)) return;
    event.preventDefault();
    if (event.shiftKey && rows[row]?.entry) anchor ||= rows[row]!.entry!.name;
    moves[event.key]!();
    if (event.shiftKey && anchor) range(row);
    else anchor = '';
    if (!rows[row]?.entry) col = 0;
    void focusCell();
  }

  // The first reading, and again when hidden entries are switched on or off.
  let shown: boolean | undefined;
  onMount(() => void open(place));
  $effect(() => {
    if (shown !== undefined && shown !== hidden) void open(place);
    shown = hidden;
  });
</script>

<section class="pane" class:active aria-label={fmt('filesPane', { n: pane + 1 })} aria-busy={loading} onfocusin={onactive} onpointerdown={onactive} data-testid="pane-{pane + 1}">
  <div class="head">
    <select class="place" value={choice} onchange={choose} aria-label={t.filesPlace} data-testid="place-{pane + 1}">
      <option value="">{t.filesRoots}</option>
      {#each fixed as id (id)}<option value="root:{id}">{rootLabel(id)}</option>{/each}
      {#if shares.some((x) => x.mounted) || share}
        <optgroup label={t.sharesTitle}>
          {#each shares.filter((x) => x.mounted || x === share) as x (x.id)}<option value="share:{x.name}">{x.name}</option>{/each}
        </optgroup>
      {/if}
    </select>
    {#if share && !share.mounted}<Badge tone="neutral">{t.sharesOff}</Badge>
    {:else if share && !share.reachable}<Badge tone="warning">{t.sharesSilent}</Badge>
    {:else if active}<Badge tone="success" data-testid="active-{pane + 1}">{t.filesActive}</Badge>
    {:else if share}<Badge tone="success">{t.sharesOn}</Badge>{/if}
  </div>
  {#if place.root !== null}
    <nav aria-label={t.filesPath}>
      <span class="hint" aria-hidden="true">{t.filesPath}:</span>
      <ol>
        {#each crumbs as c, i (i)}
          <li>
            <button type="button" class="crumb truncate" title={c.label} aria-current={i === crumbs.length - 1 ? 'location' : undefined} onclick={() => void open(c.to)}>{c.label}</button>
          </li>
        {/each}
      </ol>
    </nav>
  {/if}
  {#if storage}<p class="hint storage truncate" title={storage} data-testid="storage-{pane + 1}">{fmt('filesStorage', { where: storage })}</p>{/if}

  {#if error}<p class="error" role="alert" data-testid="error-{pane + 1}"><Icon name="warning" /><span>{error}</span></p>{/if}

  <!-- svelte-ignore a11y_interactive_supports_focus (one of its cells has the tab stop) -->
  <div class="grid" class:tiles={view === 'tiles'} class:picking={selecting || markedShown.length > 0} role="grid" aria-label={here} bind:this={grid} onkeydown={onKey}>
    {#each rows as r, i (r.key)}
      {@const e = r.entry}
      <!-- svelte-ignore a11y_interactive_supports_focus (its cells are focused; dragging is a second way) -->
      <div
        class="row"
        class:marked={e && marked.includes(e.name)}
        class:shown={e && detail === e.name}
        class:above={r.key === '..'}
        role="row"
        aria-selected={e ? marked.includes(e.name) : undefined}
        draggable={e && drag ? 'true' : undefined}
        ondragstart={(event) => {
          if (!e) return;
          // What is dragged is the marked entries, or else this one.
          if (!marked.includes(e.name)) marked = [];
          row = i;
          event.dataTransfer?.setData('text/plain', e.name);
          drag?.(true);
        }}
        ondragend={() => drag?.(false)}
        oncontextmenu={(event) => {
          if (!e || !oncontext) return;
          event.preventDefault();
          clearTimeout(press);
          context(i, { x: event.clientX, y: event.clientY });
        }}
        onpointerdown={(event) => {
          // A long press: not every touch browser sends contextmenu.
          if (event.pointerType !== 'touch') return;
          const at = { x: event.clientX, y: event.clientY };
          press = setTimeout(() => context(i, at), 600);
        }}
        onpointerup={() => clearTimeout(press)}
        onpointercancel={() => clearTimeout(press)}
        onpointerleave={() => clearTimeout(press)}
      >
        <div class="cell" role="gridcell">
          {#if e && (selecting || markedShown.length > 0)}
            <input type="checkbox" class="pick" tabindex="-1" aria-label={fmt('filesSelectToggle', { name: e.name })} checked={marked.includes(e.name)} onchange={() => toggle(e.name)} />
          {/if}
          <button
            type="button"
            class="name"
            class:still={!r.to && e?.kind !== 'file' && !selecting}
            title={r.name}
            data-row={i}
            tabindex={i === row && col === 0 ? 0 : -1}
            aria-disabled={!r.to && e?.kind !== 'file' && !selecting ? true : undefined}
            onfocus={() => ((row = i), (col = 0))}
            onclick={(event) => activate(r, event, i)}
          >
            <span class="kind" data-kind={e?.kind ?? 'directory'}><Icon name={r.icon} /></span>
            <span class="label truncate">{r.name}</span>
            {#if e?.kind === 'directory' || e?.kind === 'file'}<span class="visually-hidden">, {msg(`filesKind.${e.kind}`)}</span>{/if}
            {#if r.note}<span class="hint num">{r.note}</span>{/if}
          </button>
        </div>
        {#if e}
          <span class="size num" role="gridcell">{#if showSize}{e.kind === 'file' ? formatBytes(e.size) : msg(`filesKind.${e.kind}`)}{/if}</span>
          <span class="time num" role="gridcell" title={timeText(e.mtime)}>{#if showTime}{dayText(e.mtime)}{/if}</span>
          <div class="get" role="gridcell">
            <button
              type="button"
              class="icon-button"
              title={t.filesActions}
              aria-label={fmt('filesActionsOf', { name: e.name })}
              aria-haspopup="menu"
              data-row={i}
              tabindex={i === row && col === 1 ? 0 : -1}
              onfocus={() => ((row = i), (col = 1))}
              onclick={(event) => {
                const box = event.currentTarget.getBoundingClientRect();
                context(i, { x: box.left, y: box.bottom });
              }}
            >
              <Icon name="more" />
            </button>
          </div>
          <div class="get" role="gridcell">
            <button
              type="button"
              class="icon-button"
              title={t.filesDetails}
              aria-label={fmt('filesDetailsOf', { name: e.name })}
              data-row={i}
              tabindex={i === row && col === 2 ? 0 : -1}
              onfocus={() => ((row = i), (col = 2))}
              onclick={() => oninfo?.(e)}
            >
              <Icon name="info" />
            </button>
          </div>
        {/if}
      </div>
    {/each}
  </div>

  <div class="foot">
    {#if loading}
      <p class="hint" role="status">{t.filesLoading}</p>
    {:else if !error && place.root === null && roots.length === 0}
      <p class="hint">{t.filesNoRoots}</p>
    {:else if !error && place.root !== null && entries.length === 0}
      <p class="hint">{t.filesEmpty}</p>
    {:else if !error && place.root !== null && match !== null && rows.length <= 1}
      <p class="hint">{t.filesFilterNone}</p>
    {/if}
    {#if more && match !== null}<p class="hint" data-testid="part-{pane + 1}">{t.filesFilterPart}</p>{/if}
    {#if leftOut > 0 && !hidden && onhidden}<button type="button" class="quiet" data-testid="show-hidden-{pane + 1}" onclick={onhidden}>{t.filesHidden}</button>{/if}
    {#if more}<button type="button" aria-disabled={loading ? true : undefined} onclick={() => !loading && void loadMore()}>{t.filesMore}</button>{/if}
    {#if place.root !== null && !loading && !error}
      <div class="facts" data-testid="facts-{pane + 1}">
        <span>{more ? fmt('filesFootPart', { n: String(entries.length), total: String(total) }) : footText(entries.length, folders)}</span>
        {#if share}<span class="truncate">{share.kind.toUpperCase()} · {share.host}/{share.share.replace(/^\/+/, '')}</span>{/if}
      </div>
    {/if}
  </div>
</section>

<style>
  .pane {
    container: pane / inline-size;
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
    background: var(--color-surface-soft);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
    overflow: hidden;
  }

  .pane.active {
    border-color: var(--color-accent);
  }

  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    padding: var(--space-2) var(--space-2) 0;
  }

  .place {
    flex: 1;
    min-width: 0;
    max-width: 18rem;
    min-height: 2rem;
    font-size: var(--text-sm);
    font-weight: var(--weight-semibold);
    text-overflow: ellipsis;
  }

  nav {
    display: flex;
    align-items: baseline;
    gap: var(--space-1);
    padding: var(--space-1) var(--space-3) 0;
  }

  ol {
    display: flex;
    min-width: 0;
    flex-wrap: wrap;
    align-items: center;
    margin: 0;
    padding: 0;
    list-style: none;
  }

  li {
    display: flex;
    align-items: center;
    min-width: 0;
    max-width: 100%;
  }

  li + li::before {
    content: '/' / '';
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
  }

  .crumb {
    min-height: var(--target-min);
    padding: 0 1px;
    font-size: var(--text-xs);
    font-weight: var(--weight-medium);
    color: var(--color-text-secondary);
    background: none;
    border-color: transparent;
  }

  .crumb[aria-current] {
    font-weight: var(--weight-bold);
    color: var(--color-text);
  }

  .storage {
    margin: 0;
    padding: 0 var(--space-3) var(--space-1);
  }

  .grid {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 0 var(--space-2) var(--space-1);
  }

  .row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 4.5rem 4.5rem 1.75rem 1.75rem;
    align-items: center;
    gap: 0 var(--space-1);
    border: 1px solid transparent;
    border-radius: var(--radius-sm);
  }

  .row:hover {
    background: var(--color-surface-muted);
  }

  .row.marked,
  .row:focus-within {
    background: var(--color-accent-subtle-bg);
  }

  .row.shown {
    border-color: var(--color-accent);
  }

  .pick {
    flex: none;
    width: 1rem;
    height: 1rem;
    margin: 0;
  }

  .cell {
    display: flex;
    align-items: center;
    gap: var(--space-1);
    min-width: 0;
  }

  .cell:only-child {
    grid-column: 1 / -1;
  }

  .name {
    display: flex;
    align-items: center;
    justify-content: flex-start;
    gap: var(--space-2);
    flex: 1;
    min-width: 0;
    min-height: 2.125rem;
    padding: 0 var(--space-1);
    font-size: var(--text-sm);
    font-weight: var(--weight-medium);
    text-align: start;
    color: var(--color-text);
    background: none;
    border-color: transparent;
  }

  .name:hover:not(:disabled) {
    background: none;
  }

  .still {
    color: var(--color-text-secondary);
    cursor: default;
  }

  .kind {
    display: inline-flex;
    flex: none;
    align-items: center;
    justify-content: center;
    width: 1.5rem;
    height: 1.5rem;
    color: var(--color-text-secondary);
    background: var(--color-surface-muted);
    border-radius: var(--space-2);
  }

  .kind[data-kind='directory'] {
    color: var(--color-accent-subtle-fg);
    background: var(--color-accent-subtle-bg);
  }

  .size,
  .time {
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .icon-button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 1.75rem;
    min-width: 0;
    height: 1.75rem;
    min-height: 0;
    padding: 0;
    color: var(--color-text-secondary);
    background: none;
    border-color: transparent;
  }

  .icon-button[aria-haspopup] :global(.icon) {
    stroke-width: 3;
  }

  .error {
    display: flex;
    gap: var(--space-2);
    padding: var(--space-2) var(--space-4);
    font-size: var(--text-sm);
    color: var(--color-warning-fg);
    background: var(--color-warning-bg);
  }

  .foot {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    justify-items: start;
    gap: var(--space-1);
    padding: var(--space-1) var(--space-3) var(--space-2);
  }

  .quiet {
    min-height: var(--target-min);
    padding: 0;
    font-size: var(--text-xs);
    color: var(--color-accent);
    text-decoration: underline;
    background: none;
    border-color: transparent;
  }

  .facts {
    display: flex;
    justify-content: space-between;
    gap: var(--space-3);
    width: 100%;
    min-width: 0;
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
  }

  .facts span:first-child {
    flex: none;
  }

  /* Tiles: the same entries, with the picture above the name. */
  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(7.5rem, 1fr));
    align-content: start;
    gap: var(--space-2);
  }

  .tiles .above {
    grid-column: 1 / -1;
  }

  .tiles .row:not(.above) {
    position: relative;
    grid-template-columns: minmax(0, 1fr) auto auto;
    justify-items: center;
    padding: var(--space-1);
    background: var(--color-surface);
    border-color: var(--color-border);
  }

  .tiles .row.marked,
  .tiles .row.shown {
    border-color: var(--color-accent);
  }

  .tiles .row:not(.above) .cell {
    grid-column: 1 / -1;
    width: 100%;
  }

  .tiles .row:not(.above) .name {
    flex-direction: column;
    justify-content: center;
    gap: var(--space-1);
    padding: var(--space-2) 0 0;
    text-align: center;
  }

  .tiles .label {
    max-width: 100%;
  }

  .tiles .row:not(.above) .kind {
    width: 2.25rem;
    height: 2.25rem;
  }

  .tiles .pick {
    position: absolute;
    top: var(--space-2);
    inset-inline-start: var(--space-2);
  }

  .tiles .size {
    justify-self: start;
    padding-inline-start: var(--space-1);
  }

  .tiles .time {
    display: none;
  }

  /* A pane that is not wide leaves out the time; the details have it. */
  @container pane (max-width: 21.5rem) {
    .grid:not(.tiles) .row {
      grid-template-columns: minmax(0, 1fr) 4.25rem 1.75rem 1.75rem;
    }

    .time {
      display: none;
    }
  }

  @media (forced-colors: active) {
    .pane {
      border-color: CanvasText;
    }

    .pane.active,
    .row.marked {
      border-color: Highlight;
    }
  }

  /* Phone: touch targets of at least 44 CSS px, and 1rem text in the place
     select so that iOS does not zoom the page on focus (tokens.css). */
  @media (max-width: 39.999rem) {
    .place {
      min-height: var(--target-touch);
      font-size: 1rem;
    }

    .name {
      min-height: var(--target-touch);
    }
  }
</style>
