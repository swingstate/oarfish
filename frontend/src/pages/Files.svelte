<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../components/Badge.svelte';
  import FileManager from '../components/files/FileManager.svelte';
  import ShareForm from '../components/files/ShareForm.svelte';
  import SharesTab from '../components/files/SharesTab.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import { adminIsOpen } from '../lib/adminState.svelte';
  import { t } from '../lib/i18n';
  import { fetchShares, type Share } from '../lib/shares';

  // The page Dateien (ADR 0017 A4; docs/UI.md, "Files page"): the page of the
  // plugin Files, there only while it is active. Two tabs: the shares of other
  // machines, and the file manager. The manager stays in the page while the
  // other tab is shown, so a transfer goes on.
  type Tab = 'shares' | 'manager';
  const tabs: Tab[] = ['shares', 'manager'];
  let tab = $state<Tab>('manager');
  let buttons: Array<HTMLButtonElement | undefined> = $state([]);
  let manager: FileManager | undefined = $state();

  let shares = $state<Share[] | null>(null);
  let loaded = $state(false);
  let connecting = $state(false);

  async function load(): Promise<void> {
    shares = await fetchShares();
    loaded = true;
  }
  onMount(load);

  function onTabKey(e: KeyboardEvent, i: number): void {
    const next = { ArrowRight: (i + 1) % 2, ArrowLeft: (i + 1) % 2, Home: 0, End: 1 }[e.key];
    if (next === undefined) return;
    e.preventDefault();
    tab = tabs[next]!;
    buttons[next]?.focus();
  }

  function open(name: string): void {
    tab = 'manager';
    manager?.show({ root: 'mnt', path: name });
  }
</script>

<PageHeader title={t.navFiles}>
  {#snippet aside()}
    {#if !adminIsOpen()}<Badge tone="neutral" icon="lock">{t.filesReadOnly}</Badge>{/if}
  {/snippet}
</PageHeader>

<div class="page">
  <div class="tabs" role="tablist" aria-label={t.navFiles}>
    {#each tabs as id, i (id)}
      <button
        type="button"
        role="tab"
        id="files-tab-{id}"
        aria-selected={tab === id}
        aria-controls="files-panel-{id}"
        tabindex={tab === id ? 0 : -1}
        bind:this={buttons[i]}
        onclick={() => (tab = id)}
        onkeydown={(e) => onTabKey(e, i)}
        data-testid="tab-{id}">{id === 'shares' ? t.filesTabShares : t.filesTabManager}</button
      >
    {/each}
  </div>
  <div class="panel" role="tabpanel" id="files-panel-shares" aria-labelledby="files-tab-shares" hidden={tab !== 'shares'}>
    <SharesTab {shares} {loaded} onreload={load} onconnect={() => (connecting = true)} onopen={open} />
  </div>
  <div class="panel" role="tabpanel" id="files-panel-manager" aria-labelledby="files-tab-manager" hidden={tab !== 'manager'}>
    <FileManager bind:this={manager} shares={shares ?? []} onconnect={() => (loaded && shares === null ? (tab = 'shares') : (connecting = true))} onshares={() => (tab = 'shares')} />
  </div>
</div>

{#if connecting}
  <ShareForm
    onclose={() => (connecting = false)}
    onadded={() => {
      connecting = false;
      void load();
    }}
  />
{/if}

<style>
  .page,
  .panel {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-3);
  }

  .panel[hidden] {
    display: none;
  }

  .tabs {
    display: flex;
    justify-self: start;
    gap: var(--space-1);
    padding: 3px;
    background: var(--color-surface-muted);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-full);
  }

  .tabs button {
    min-height: 1.75rem;
    padding: 0 var(--space-4);
    color: var(--color-text-secondary);
    background: transparent;
    border: 1px solid transparent;
    border-radius: var(--radius-full);
  }

  .tabs button[aria-selected='true'] {
    font-weight: var(--weight-semibold);
    color: var(--color-text);
    background: var(--color-surface);
    border-color: var(--color-border);
    box-shadow: var(--shadow-card);
  }

  @media (forced-colors: active) {
    .tabs button[aria-selected='true'] {
      border-color: Highlight;
    }
  }
</style>
