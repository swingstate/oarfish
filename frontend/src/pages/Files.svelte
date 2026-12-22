<script lang="ts">
  import Badge from '../components/Badge.svelte';
  import Dialog from '../components/Dialog.svelte';
  import FilePane from '../components/FilePane.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import Switch from '../components/Switch.svelte';
  import { fetchText, filesErrorText, startDownload, type FileEntry } from '../lib/files.svelte';
  import { t } from '../lib/i18n';

  // The page Dateien (ADR 0017, F2; docs/UI.md, "Files page"): two panes that
  // read. There is no control that changes anything on the hardware.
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
  {#snippet aside()}<Badge tone="neutral" icon="lock">{t.filesReadOnly}</Badge>{/snippet}
</PageHeader>

<div class="files" data-testid="files-page">
  <div class="bar">
    <div class="choice" role="group" aria-label={t.filesPaneChoice}>
      {#each panes as p (p)}
        <button type="button" class="truncate" aria-pressed={active === p} onclick={() => (active = p)}>{p + 1}: {labels[p]}</button>
      {/each}
    </div>
    <div class="switch"><Switch label={t.filesHidden} checked={hidden} onchange={(v) => (hidden = v)} testid="hidden-switch" /></div>
  </div>
  <div class="panes">
    {#each panes as p (p)}
      <div class="slot" class:away={active !== p}>
        <FilePane pane={p} active={active === p} {hidden} onactive={() => (active = p)} onview={(root, path, e) => void view(root, path, e)} onplace={(l) => (labels[p] = l)} />
      </div>
    {/each}
  </div>
</div>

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

  /* The choice of the pane exists only where one pane is shown. */
  .choice {
    display: none;
    gap: var(--space-1);
    min-width: 0;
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
    height: max(20rem, calc(100vh - 11rem));
  }

  @media (max-width: 47.999rem) {
    .choice {
      display: flex;
    }

    .panes {
      grid-template-columns: minmax(0, 1fr);
    }

    .slot {
      height: max(20rem, calc(100vh - 19rem));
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
