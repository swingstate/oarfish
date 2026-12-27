<script lang="ts">
  import { fileIcon, fileType, footText, placeText, rootLabel, timeText, usedText, type FileEntry, type Place } from '../../lib/files.svelte';
  import { formatBytes } from '../../lib/format';
  import { fmt, msg, t } from '../../lib/i18n';
  import type { MenuEntry } from '../../lib/menu';
  import type { Share } from '../../lib/shares';
  import Icon from '../Icon.svelte';

  // The details of the page Dateien (ADR 0017 A4): the folder of the active
  // pane, or the entry somebody asked for, with what can be done with it. It
  // shows what is loaded; only the content of a folder is counted, on request.
  interface Props {
    place: Place;
    share?: Share;
    entry: FileEntry | null;
    summary?: { folders: number; loaded: number; total: number; more: boolean };
    actions: MenuEntry[];
    inside: { entries: number; bytes: number } | 'counting' | { error: string } | null;
    oncount: () => void;
    onrun: (run: () => void) => void;
    onclose: () => void;
  }
  let { place, share, entry, summary, actions, inside, oncount, onrun, onclose }: Props = $props();

  const title = $derived(entry?.name ?? (place.root === null ? t.filesRoots : place.path === '' ? rootLabel(place.root) : place.path.slice(place.path.lastIndexOf('/') + 1)));
  const kind = $derived.by(() => {
    if (!entry) return t['filesKind.directory'];
    const type = entry.kind === 'file' ? fileType(entry.name) : null;
    return type ? msg(`filesType.${type}`) : msg(`filesKind.${entry.kind}`);
  });
</script>

<aside aria-label={t.filesDetails} data-testid="files-details">
  <div class="top">
    <div class="titles">
      <p class="over">{entry ? t.filesChosen : t.filesCurrentFolder}</p>
      <h2 title={title}>{title}</h2>
    </div>
    <button type="button" class="close" title={t.filesDetailsClose} aria-label={t.filesDetailsClose} onclick={onclose}><Icon name="close" /></button>
  </div>

  <div class="picture">
    <span class="big" data-kind={entry?.kind ?? 'directory'}><Icon name={entry ? fileIcon(entry) : 'folder'} /></span>
    {#if !entry}<p>{t.filesDetailsHint}</p>{/if}
  </div>

  <h3>{t.filesProperties}</h3>
  <dl data-testid="files-properties-list">
    {#if entry}
      <div><dt>{t.filesDlgName}</dt><dd>{entry.name}</dd></div>
    {/if}
    <div><dt>{t.filesPropKind}</dt><dd>{kind}</dd></div>
    {#if entry?.kind === 'file'}<div><dt>{t.filesSortSize}</dt><dd>{formatBytes(entry.size)}</dd></div>{/if}
    {#if entry}<div><dt>{t.filesSortTime}</dt><dd>{timeText(entry.mtime)}</dd></div>{/if}
    {#if !entry && place.root !== null && summary}
      <div><dt>{t.filesPropInside}</dt><dd>{summary.more ? fmt('filesFootPart', { n: String(summary.loaded), total: String(summary.total) }) : footText(summary.loaded, summary.folders)}</dd></div>
    {/if}
    {#if entry?.kind === 'directory'}
      <div>
        <dt>{t.filesPropInside}</dt>
        <dd role="status">
          {#if inside === null}<button type="button" data-testid="files-count" onclick={oncount}>{t.filesCount}</button>
          {:else if inside === 'counting'}{t.filesDlgCounting}
          {:else if 'error' in inside}{inside.error}
          {:else}{fmt('filesDlgCount', { entries: String(inside.entries), size: formatBytes(inside.bytes) ?? '' })}{/if}
        </dd>
      </div>
    {/if}
    {#if place.root !== null}<div><dt>{t.filesPath}</dt><dd>{placeText(place.root, place.path)}</dd></div>{/if}
    {#if share}<div><dt>{t.sharesHost}</dt><dd>{share.host}</dd></div>{/if}
  </dl>
  {#if entry?.used}<p class="used" data-testid="files-used">{usedText(entry)}</p>{/if}

  {#if actions.length > 0}
    <h3>{t.filesActions}</h3>
    <div class="actions">
      {#each actions as a, i (i)}
        {#if 'id' in a}<button type="button" class:warn={a.id === 'delete'} data-testid="detail-{a.id}" onclick={() => onrun(a.run)}>{a.label}</button>{/if}
      {/each}
    </div>
  {/if}
</aside>

<style>
  aside {
    display: grid;
    align-content: start;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-3);
    height: 100%;
    padding: var(--space-3);
    overflow-y: auto;
    background: var(--color-surface-soft);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
  }

  .top {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .titles {
    min-width: 0;
  }

  .over,
  h3 {
    margin: 0;
    font-size: var(--text-xs);
    font-weight: var(--weight-semibold);
    color: var(--color-text-secondary);
  }

  h2 {
    margin: 0;
    font-size: var(--text-md);
    overflow-wrap: anywhere;
  }

  .close {
    display: inline-flex;
    flex: none;
    align-items: center;
    justify-content: center;
    width: 1.75rem;
    min-height: 1.75rem;
    padding: 0;
    color: var(--color-text-secondary);
    background: none;
    border-color: transparent;
  }

  .picture {
    display: grid;
    justify-items: center;
    gap: var(--space-2);
    padding: var(--space-3);
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
  }

  .picture p {
    margin: 0;
    font-size: var(--text-xs);
    text-align: center;
    color: var(--color-text-secondary);
  }

  .big {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 3rem;
    height: 3rem;
    font-size: var(--text-lg);
    color: var(--color-text-secondary);
    background: var(--color-surface-muted);
    border-radius: var(--radius-md);
  }

  .big[data-kind='directory'] {
    color: var(--color-accent-subtle-fg);
    background: var(--color-accent-subtle-bg);
  }

  dl {
    margin: 0;
    font-size: var(--text-xs);
  }

  dl div {
    display: grid;
    grid-template-columns: 5rem minmax(0, 1fr);
    align-items: center;
    gap: var(--space-2);
    min-height: 1.75rem;
  }

  dl div + div {
    border-top: 1px solid var(--color-border);
  }

  dt {
    color: var(--color-text-secondary);
  }

  dd {
    margin: 0;
    padding: var(--space-1) 0;
    overflow-wrap: anywhere;
  }

  dd button {
    min-height: 1.5rem;
    padding: 0 var(--space-2);
    font-size: var(--text-xs);
  }

  .used {
    margin: 0;
    font-size: var(--text-xs);
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .warn {
    color: var(--color-critical-fg);
  }

  /* Phone: touch targets of at least 44 CSS px (tokens.css). */
  @media (max-width: 39.999rem) {
    .close {
      width: var(--target-touch);
      min-height: var(--target-touch);
    }

    dd button {
      min-height: var(--target-touch);
    }
  }
</style>
