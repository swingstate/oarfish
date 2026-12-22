<script lang="ts">
  import { onMount } from 'svelte';
  import FoldCard from './FoldCard.svelte';
  import KeyValueList from './KeyValueList.svelte';
  import { fetchHost, hostRows, type HostRow } from '../lib/host';
  import { t } from '../lib/i18n';

  // The Host card (ADR 0015 P10 H1, G8.2): what the inventory found, read
  // only. It loads on its own, so the rest of the Gerät page does not wait
  // for it and does not fail with it.
  let phase = $state<'loading' | 'error' | 'ready'>('loading');
  let rows = $state<HostRow[]>([]);

  async function load() {
    phase = 'loading';
    const result = await fetchHost();
    if (result.ok) {
      rows = hostRows(result.inventory);
      phase = 'ready';
    } else {
      phase = 'error';
    }
  }

  onMount(load);

  const ports = $derived(rows.find((r) => r.kind === 'listener'));
  const truncated = $derived(rows.some((r) => r.truncated));
</script>

<FoldCard id="host" title={t.hostHeading} data-state={phase}>
  {#if phase === 'loading'}
    <p role="status">{t.hostLoading}</p>
  {:else if phase === 'error'}
    <div role="alert" class="error">
      <p>{t.hostError}</p>
      <button type="button" onclick={load}>{t.hostReload}</button>
    </div>
  {:else}
    <div class="cols">
      {#each [rows.slice(0, Math.ceil(rows.length / 2)), rows.slice(Math.ceil(rows.length / 2))] as half, i (i)}
        <KeyValueList lined items={half.map((r) => ({ label: r.label, value: r.value, placeholder: t.hostUnknown, testid: 'host-' + r.kind }))} />
      {/each}
    </div>
    {#if ports && ports.items.length > 0}
      <details>
        <summary>{t.hostPortsDetails}</summary>
        <ul class="ports">
          {#each ports.items as item, i (i)}
            <li>{item}</li>
          {/each}
        </ul>
      </details>
    {/if}
    {#if truncated}<p class="secondary">{t.hostTruncated}</p>{/if}
  {/if}
</FoldCard>

<style>
  .secondary {
    color: var(--color-text-secondary);
  }

  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 19rem), 1fr));
    column-gap: var(--space-6);
  }

  .error {
    display: grid;
    gap: var(--space-2);
    justify-items: start;
  }

  .ports {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-1);
    padding: var(--space-1) 0 0 var(--space-4);
    list-style: disc;
    font-size: var(--text-sm);
    overflow-wrap: anywhere;
  }
</style>
