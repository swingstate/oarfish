<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { formatBytes } from '../lib/format';
  import { fetchListing, fetchRoots, filesErrorText, joinPath, keepPlace, parentOf, placeOf, rootDir, rootLabel, sorted, startDownload, timeText, type FileEntry, type Place } from '../lib/files.svelte';
  import { fmt, msg, t } from '../lib/i18n';
  import type { IconName } from '../lib/icons';
  import Icon from './Icon.svelte';

  // One pane of the page Dateien (ADR 0017 R1.5): a path line and a listing.
  // The listing is a grid with one tab stop: the arrow keys move in it, Enter
  // opens, Backspace goes one level up, Tab leaves it for the other pane.
  interface Props {
    pane: 0 | 1;
    active: boolean;
    hidden: boolean;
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
    /** A field that narrows the listing by name. */
    filtering?: boolean;
    /** The menu of a row is asked for, at this place in the window. */
    oncontext?: (at: { x: number; y: number }) => void;
  }
  let { pane, active, hidden, onactive, onview, onplace, drag, sort = 'name', showSize = true, showTime = true, filtering = false, oncontext }: Props = $props();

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
  let downloading = $state(false);
  let row = $state(0);
  let col = $state(0);
  let grid: HTMLElement | undefined = $state();
  // The marked entries by name (F3). They go with the folder that is left.
  let marked = $state<string[]>([]);
  let filter = $state('');
  // Where a range with Shift starts.
  let anchor = '';
  let press: ReturnType<typeof setTimeout> | undefined;
  // Only the newest request may change the pane.
  let turn = 0;

  const icons: Record<FileEntry['kind'], IconName> = { directory: 'folder', file: 'file', link: 'link', other: 'info' };

  const rows = $derived.by<Row[]>(() => {
    const { root, path } = place;
    if (root === null) return roots.map((id) => ({ key: id, name: rootLabel(id), note: rootDir(id), icon: 'folder', to: { root: id, path: '' } }));
    const want = filtering ? filter.trim().toLocaleLowerCase() : '';
    const found = sorted(entries).filter((e) => want === '' || e.name.toLocaleLowerCase().includes(want));
    // Largest and newest first; the order by name stays among equals.
    const by = (e: FileEntry): number => (sort === 'size' ? (e.kind === 'file' ? e.size : 0) : Date.parse(String(e.mtime)) || Number(e.mtime) || 0);
    if (sort !== 'name') found.sort((a, b) => Number(b.kind === 'directory') - Number(a.kind === 'directory') || by(b) - by(a));
    const list = found.map<Row>((e) => ({ key: '/' + e.name, name: e.name, icon: icons[e.kind], entry: e, to: e.kind === 'directory' ? { root, path: joinPath(path, e.name) } : undefined }));
    return [{ key: '..', name: t.filesUp, icon: 'up', to: parentOf(place) }, ...list];
  });

  /** The path line: the folders, the root, and each folder below it. */
  const crumbs = $derived.by<{ label: string; to: Place }[]>(() => {
    const out: { label: string; to: Place }[] = [{ label: t.filesRoots, to: { root: null, path: '' } }];
    if (place.root === null) return out;
    out.push({ label: rootDir(place.root), to: { root: place.root, path: '' } });
    let at = '';
    for (const name of place.path === '' ? [] : place.path.split('/')) {
      at = joinPath(at, name);
      out.push({ label: name, to: { root: place.root, path: at } });
    }
    return out;
  });
  $effect(() => onplace(crumbs.at(-1)!.label));

  // Another order or filter puts other entries under the cursor: it goes to the top.
  $effect(() => {
    void [sort, filter, filtering];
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
    more = false;
    marked = [];
    filter = '';
    anchor = '';
    if (!answer.ok) error = filesErrorText(answer.code, answer.retryAfter);
    else if (Array.isArray(answer.value)) roots = answer.value;
    else {
      entries = answer.value.entries;
      leftOut = answer.value.left_out;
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

  async function download(entry: FileEntry): Promise<void> {
    if (place.root === null || downloading) return;
    downloading = true;
    error = null;
    const answer = await startDownload(place.root, joinPath(place.path, entry.name));
    downloading = false;
    if (!answer.ok) error = filesErrorText(answer.code, answer.retryAfter, true);
  }

  /** Where the pane is, and which entries are marked (or the one the cursor is on). */
  export function selection(): { root: string | null; path: string; names: string[]; entries: FileEntry[] } {
    // What the filter hides is never acted on, marked or not.
    const shown = new Set(rows.flatMap((r) => (r.entry ? [r.entry.name] : [])));
    const chosen = marked.filter((n) => shown.has(n));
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

  export function goTo(to: Place): void {
    void open(to, { focus: true });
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
    onactive();
    oncontext(at);
  }

  /** Reads the folder again; the marks are dropped. */
  export async function reload(): Promise<void> {
    await open(place);
  }

  function toggle(name: string): void {
    marked = marked.includes(name) ? marked.filter((n) => n !== name) : [...marked, name];
  }

  function activate(r: Row, event?: MouseEvent, i = 0): void {
    if (r.entry && event && (event.shiftKey || event.ctrlKey || event.metaKey)) {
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

  function onKey(event: KeyboardEvent): void {
    if (event.altKey || event.ctrlKey || event.metaKey) return;
    const last = rows.length - 1;
    const moves: Record<string, () => void> = {
      ArrowDown: () => (row = Math.min(last, row + 1)),
      ArrowUp: () => (row = Math.max(0, row - 1)),
      PageDown: () => (row = Math.min(last, row + 10)),
      PageUp: () => (row = Math.max(0, row - 10)),
      Home: () => (row = 0),
      End: () => (row = last),
      ArrowRight: () => (col = rows[row]?.entry?.kind === 'file' ? 1 : 0),
      ArrowLeft: () => (col = 0),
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
    if (rows[row]?.entry?.kind !== 'file') col = 0;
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

<section class="pane" class:active aria-label={fmt('filesPane', { n: pane + 1 })} aria-busy={loading} onfocusin={onactive} data-testid="pane-{pane + 1}">
  <nav aria-label={t.filesPath}>
    <ol>
      {#each crumbs as c, i (i)}
        <li>
          <button type="button" class="crumb truncate" title={c.label} aria-current={i === crumbs.length - 1 ? 'location' : undefined} onclick={() => void open(c.to)}>{c.label}</button>
        </li>
      {/each}
    </ol>
  </nav>

  {#if filtering && place.root !== null}
    <input type="search" class="filter" bind:value={filter} aria-label={t.filesFilter} placeholder={t.filesFilter} autocomplete="off" data-testid="filter-{pane + 1}" />
  {/if}

  {#if error}<p class="error" role="alert" data-testid="error-{pane + 1}"><Icon name="warning" /><span>{error}</span></p>{/if}

  <!-- svelte-ignore a11y_interactive_supports_focus (one of its cells has the tab stop) -->
  <div class="grid" role="grid" aria-label={crumbs.at(-1)!.label} bind:this={grid} onkeydown={onKey}>
    {#each rows as r, i (r.key)}
      {@const e = r.entry}
      <!-- svelte-ignore a11y_interactive_supports_focus (its cells are focused; dragging is a second way) -->
      <div
        class="row"
        class:marked={e && marked.includes(e.name)}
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
          {#if e}
            <input type="checkbox" class="pick" tabindex="-1" aria-label={fmt('filesSelectToggle', { name: e.name })} checked={marked.includes(e.name)} onchange={() => toggle(e.name)} />
          {/if}
          <button
            type="button"
            class="name"
            class:still={!r.to && e?.kind !== 'file'}
            title={r.name}
            data-row={i}
            tabindex={i === row && col === 0 ? 0 : -1}
            aria-disabled={!r.to && e?.kind !== 'file' ? true : undefined}
            onfocus={() => ((row = i), (col = 0))}
            onclick={(event) => activate(r, event, i)}
          >
            <span class="kind" data-kind={e?.kind ?? 'directory'}><Icon name={r.icon} /></span>
            <span class="truncate">{r.name}</span>
            {#if e?.kind === 'directory' || e?.kind === 'file'}<span class="visually-hidden">, {msg(`filesKind.${e.kind}`)}</span>{/if}
            {#if r.note}<span class="hint num">{r.note}</span>{/if}
          </button>
        </div>
        {#if e}
          <span class="size num" role="gridcell">{#if showSize}{e.kind === 'file' ? formatBytes(e.size) : e.kind === 'directory' ? '' : msg(`filesKind.${e.kind}`)}{/if}</span>
          <span class="time num" role="gridcell">{#if showTime}{timeText(e.mtime)}{/if}</span>
          <div class="get" role="gridcell">
            {#if e.kind === 'file'}
              <button
                type="button"
                class="icon-button"
                title={t.filesDownload}
                aria-label={fmt('filesDownloadOf', { name: e.name })}
                data-row={i}
                tabindex={i === row && col === 1 ? 0 : -1}
                aria-disabled={downloading ? true : undefined}
                onfocus={() => ((row = i), (col = 1))}
                onclick={() => void download(e)}
              >
                <Icon name="download" />
              </button>
            {/if}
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
    {:else if !error && filtering && filter.trim() !== '' && rows.length <= 1}
      <p class="hint">{t.filesFilterNone}</p>
    {/if}
    {#if leftOut > 0}<p class="hint" data-testid="left-out-{pane + 1}">{leftOut === 1 ? t.filesLeftOutOne : fmt('filesLeftOut', { n: leftOut })}</p>{/if}
    {#if more}<button type="button" aria-disabled={loading ? true : undefined} onclick={() => !loading && void loadMore()}>{t.filesMore}</button>{/if}
  </div>
</section>

<style>
  .pane {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
    background: var(--color-surface);
    border: 1px solid transparent;
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-card);
    overflow: hidden;
  }

  .pane.active {
    border-color: var(--color-accent);
  }

  nav {
    padding: var(--space-2) var(--space-3);
    border-bottom: 1px solid var(--color-border);
  }

  ol {
    display: flex;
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
    color: var(--color-text-secondary);
  }

  .crumb {
    min-height: var(--target-min);
    padding: 0 var(--space-2);
    font-size: var(--text-sm);
    font-weight: var(--weight-medium);
    color: var(--color-text-secondary);
    background: none;
    border-color: transparent;
  }

  .crumb[aria-current] {
    font-weight: var(--weight-bold);
    color: var(--color-text);
  }

  .filter {
    margin: var(--space-1) var(--space-3) 0;
    font-size: var(--text-sm);
  }

  .grid {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: var(--space-1) var(--space-2);
  }

  .row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 5.5rem 8.75rem 2rem;
    align-items: center;
    gap: 0 var(--space-2);
    border-radius: var(--radius-sm);
  }

  .row.marked {
    background: var(--color-accent-subtle-bg);
  }

  .pick {
    flex: none;
    width: 1rem;
    height: 1rem;
    margin: 0;
  }

  .row:hover {
    background: var(--color-surface-muted);
  }

  .row:focus-within {
    background: var(--color-accent-subtle-bg);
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
    min-height: 2rem;
    padding: 0 var(--space-2);
    font-size: var(--text-sm);
    font-weight: var(--weight-regular);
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
    color: var(--color-text-secondary);
  }

  .kind[data-kind='directory'] {
    color: var(--color-accent);
  }

  .size,
  .time {
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
    text-align: end;
    white-space: nowrap;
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
    justify-items: start;
    gap: var(--space-2);
    padding: 0 var(--space-4) var(--space-3);
  }

  /* A pane that is not wide shows the size under no heading and leaves out the time. */
  @container panes (max-width: 58rem) {
    .row {
      grid-template-columns: minmax(0, 1fr) 5rem 2rem;
    }

    .cell:only-child {
      grid-column: 1 / -1;
    }

    .time {
      display: none;
    }
  }

  @media (forced-colors: active) {
    .pane {
      border-color: CanvasText;
    }

    .pane.active {
      border-color: Highlight;
    }
  }
</style>
