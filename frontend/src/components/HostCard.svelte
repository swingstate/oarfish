<script lang="ts">
  import { onMount } from 'svelte';
  import Card from './Card.svelte';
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

<Card id="host" title={t.hostHeading} icon="network" wide data-state={phase}>
  <p class="secondary">{t.hostIntro}</p>
  {#if phase === 'loading'}
    <p role="status">{t.hostLoading}</p>
  {:else if phase === 'error'}
    <div role="alert" class="error">
      <p>{t.hostError}</p>
      <button type="button" onclick={load}>{t.hostReload}</button>
    </div>
  {:else}
    <KeyValueList
      items={rows.map((r) => ({ label: r.label, value: r.value, placeholder: t.hostUnknown, testid: 'host-' + r.kind }))}
    />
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
</Card>

<style>
  .secondary {
    color: var(--color-text-secondary);
  }

  .error {
    display: grid;
    gap: var(--space-2);
    justify-items: start;
  }

  details {
    margin-top: var(--space-3);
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
