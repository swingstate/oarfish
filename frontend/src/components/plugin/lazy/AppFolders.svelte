<script lang="ts">
  import { placeText } from '../../../lib/appTemplates';
  import { coversFixed, fixedPaths, type AppDraft } from '../../../lib/appSettings';
  import { driveText } from '../../../lib/driveNames.svelte';
  import { t } from '../../../lib/i18n';
  import { insideValid, maxFolders } from '../../../lib/ownContainer';
  import type { ContainerDetails } from '../../../lib/plugins.svelte';
  import Icon from '../../Icon.svelte';
  import AppTable from './AppTable.svelte';
  import FolderPick from './FolderPick.svelte';

  // The tab "Ordner" of the window of an app: each folder with the place it has
  // on the hardware, in the container, and what the container may do there. An
  // app of the list keeps the folders the list sets and can get existing ones
  // beside them. What cannot be changed here shows the same table to look at.
  interface Props {
    /** Set where folders can change. */
    draft?: AppDraft;
    /** The place of the folders Oarfish makes for it. */
    place?: string;
    /** What the engine says: every folder, or beside a draft those that stay. */
    mounts?: NonNullable<ContainerDetails['mounts']>;
    /** An app of the list: its folders are set by the list. */
    listed?: boolean;
    disabled: boolean;
    errorText: (code: string) => string;
  }
  let { draft = $bindable(), place = '', mounts = [], listed = false, disabled, errorText }: Props = $props();

  const fixed = $derived(fixedPaths(mounts));
  // The folder whose place is being chosen.
  let picking = $state<number | null>(null);
  const columns = [
    { label: t.appsColHost, width: 'minmax(0, 1.4fr)' },
    { label: t.appsColInside, width: 'minmax(0, 1fr)' },
    { label: t.appsColAccess, width: '11rem' },
  ];

  // A drive below /mnt by its name, the rest as a path.
  function parts(source: string): { drive: string | null; path: string } {
    const m = /^\/mnt\/([^/]+)(\/.*)?$/.exec(source);
    return { drive: m ? driveText(m[1]!) : null, path: source };
  }

  // The list of folders opens below its line: on a full tab that is out of sight.
  function show(element: HTMLElement): () => void {
    const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(() => element.scrollIntoView({ block: 'nearest' }));
    observer?.observe(element);
    return () => observer?.disconnect();
  }

  function add(existing: boolean): void {
    draft!.folders.push({ inside: '', existing, drive: '', path: '', write: !existing });
    picking = existing ? draft!.folders.length - 1 : null;
  }
  function remove(i: number): void {
    draft!.folders.splice(i, 1);
    picking = null;
  }
</script>

{#snippet mounted(m: NonNullable<ContainerDetails['mounts']>[number], column: number)}
  {#if column === 0}
    {#if m.source}
      {@const p = parts(m.source)}
      <span class="where">{@render where(draft ? [p.drive, t.appsFolderByApp].filter(Boolean).join(' · ') : p.drive, p.path)}</span>
    {:else}<span class="help">{m.kind === 'tmpfs' ? t.appsFolderMemory : m.kind === 'volume' ? t.appsFolderVolume : t.unavailableValue}</span>{/if}
  {:else if column === 1}<span class="path">{m.path}</span>
  {:else}{m.write ? t.appsAccessWrite : t.appsAccessRead}{/if}
{/snippet}

{#snippet where(title: string | null, path: string)}
  {#if path}<span class="path">{path}</span>{/if}
  {#if title}<span class="help">{title}</span>{/if}
{/snippet}

{#if draft}
  {#if mounts.length + draft.folders.length}
    <AppTable label={t.ownFolders} {columns} count={mounts.length + draft.folders.length} kept={mounts.length} {disabled} entry={(i) => draft!.folders[i - mounts.length]?.inside ?? ''} onremove={(i) => remove(i - mounts.length)}>
      {#snippet cell(row, column)}
        {@const i = row - mounts.length}
        {@const f = draft!.folders[i]}
        {#if !f}{@render mounted(mounts[row]!, column)}
        {:else if column === 0}
          <span class="host">
            <span class="where">
              {#if !f.existing}{@render where(placeText(place), '')}<span class="strong">{t.appsFolderOwn}</span>
              {:else if f.path}{@render where(driveText(f.drive), `/mnt/${f.drive}/${f.path}`)}
              {:else}<span class="help">{t.ownPickNone}</span>{/if}
            </span>
            {#if f.existing}
              <button type="button" class="round" {disabled} aria-expanded={picking === i} title={t.appsFolderPick} aria-label={t.appsFolderPick} onclick={() => (picking = picking === i ? null : i)} data-testid="apps-folder-pick"><Icon name="folder" /></button>
            {/if}
          </span>
        {:else if column === 1}
          <input type="text" class="mono" bind:value={f.inside} {disabled} placeholder="/data" autocapitalize="off" spellcheck="false" aria-label={t.appsColInside} aria-invalid={f.inside === '' || (insideValid(f.inside) && !coversFixed(f.inside, fixed)) ? undefined : 'true'} data-testid="apps-folder-inside" />
        {:else if f.existing}
          <select value={f.write ? 'write' : 'read'} {disabled} aria-label={t.appsColAccess} onchange={(e) => (f.write = e.currentTarget.value === 'write')} data-testid="apps-folder-access">
            <option value="read">{t.appsAccessRead}</option>
            <option value="write">{t.appsAccessWrite}</option>
          </select>
        {:else}{t.appsAccessWrite}{/if}
      {/snippet}
      {#snippet below(row)}
        {@const i = row - mounts.length}
        {@const f = draft!.folders[i]}
        {#if f}
          {#if coversFixed(f.inside, fixed)}<p class="wrong" role="alert">{t.appsFolderTaken}</p>{/if}
          {#if f.existing && f.write}<p class="warn">{listed ? t.appsFolderWriteWarn : t.ownFolderWriteWarn}</p>{/if}
          {#if picking === i}
            <div class="pick" {@attach show}>
              <FolderPick
                drive={f.drive}
                path={f.path}
                {errorText}
                onpick={(d, p) => {
                  f.drive = d;
                  f.path = p;
                }}
              />
            </div>
          {/if}
        {/if}
      {/snippet}
    </AppTable>
  {:else}
    <p class="empty">{t.appsFoldersNone}</p>
  {/if}
  {#if draft.folders.length < maxFolders}
    <div class="adds">
      <button type="button" {disabled} onclick={() => add(true)} data-testid="apps-folder-existing">{t.ownFolderExisting}</button>
      {#if !listed}<button type="button" {disabled} onclick={() => add(false)} data-testid="apps-folder-new">{t.ownFolderNew}</button>{/if}
    </div>
  {/if}
{:else if mounts.length}
  <AppTable label={t.ownFolders} {columns} count={mounts.length}>
    {#snippet cell(i, column)}
      {@render mounted(mounts[i]!, column)}
    {/snippet}
  </AppTable>
  {#if listed}<p class="help note">{t.appsFoldersFixed}</p>{/if}
{:else}
  <p class="empty">{t.appsFoldersNone}</p>
{/if}

<style>
  .host {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .where {
    display: grid;
    min-width: 0;
  }

  .path,
  .mono {
    font-family: var(--font-mono);
    font-size: var(--text-sm);
    overflow-wrap: anywhere;
  }

  .strong {
    order: -1;
    font-weight: var(--weight-medium);
  }

  .help,
  .empty {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .empty,
  .note {
    padding-block: var(--space-3);
  }

  .warn {
    padding-bottom: var(--space-2);
    font-size: var(--text-sm);
    color: var(--color-warning-fg);
  }

  .wrong {
    padding-bottom: var(--space-2);
    font-size: var(--text-sm);
    color: var(--color-critical-fg);
  }

  .pick {
    margin-bottom: var(--space-3);
  }

  .adds {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .round {
    display: inline-flex;
    flex: none;
    align-items: center;
    justify-content: center;
    width: 2.25rem;
    min-height: 2.25rem;
    padding: 0;
    border-radius: var(--radius-full);
  }

  [aria-invalid='true'] {
    border: 2px solid var(--color-critical-border);
  }

  /* iOS zooms the page for a smaller text in a field. */
  @media (max-width: 39.999rem) {
    input.mono {
      font-size: 1rem;
    }
  }
</style>
