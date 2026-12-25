<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from './Badge.svelte';
  import FoldCard from './FoldCard.svelte';
  import Icon from './Icon.svelte';
  import KeyValueList from './KeyValueList.svelte';
  import type { Device } from '../lib/device';
  import { fetchHost, hostRows, type HostInventory, type HostRow } from '../lib/host';
  import { fmt, msg, t } from '../lib/i18n';

  // The Diagnose card of the page Hardware: the capability checks of the
  // detection and what the host inventory found (ADR 0015 P10 H1, G8.2),
  // closed at first and read only. The inventory loads on its own, so the rest
  // of the page does not wait for it and does not fail with it.
  interface Props {
    capabilities: Device['capabilities'];
    matchedBy: string;
    /** Further facts of the detection, in the foot of the checks. */
    facts?: { label: string; value: string }[];
    /** The page shows the container engines of the inventory itself. */
    onInventory?: (inventory: HostInventory) => void;
  }
  let { capabilities, matchedBy, facts = [], onInventory }: Props = $props();

  let phase = $state<'loading' | 'error' | 'ready'>('loading');
  let rows = $state<HostRow[]>([]);

  async function load() {
    phase = 'loading';
    const result = await fetchHost();
    if (result.ok) {
      rows = hostRows(result.inventory);
      onInventory?.(result.inventory);
      phase = 'ready';
    } else {
      phase = 'error';
    }
  }

  onMount(load);

  const software = ['container_engine', 'manager', 'unit', 'package'];
  const items = (list: HostRow[]) => list.map((r) => ({ label: r.label, value: r.value, placeholder: t.hostUnknown, testid: 'host-' + r.kind }));
  const system = $derived(rows.filter((r) => r.kind !== 'listener' && !software.includes(r.kind)));
  const programs = $derived(rows.filter((r) => software.includes(r.kind)));
  const listener = $derived(rows.find((r) => r.kind === 'listener'));
  const truncated = $derived(rows.some((r) => r.truncated));
  const available = $derived(capabilities.filter((c) => c.available).length);
</script>

<FoldCard id="diagnosis" title={t.diagHeading} data-state={phase}>
  {#snippet aside()}
    <Badge tone={available === capabilities.length ? 'success' : 'neutral'} icon={available === capabilities.length ? 'success' : 'info'} data-testid="diag-summary">
      {fmt('diagChecks', { available, total: capabilities.length })}{#if listener && listener.value !== null}{' · '}{fmt('diagPorts', { count: listener.ports.length })}{/if}
    </Badge>
  {/snippet}

  <section class="panel" aria-labelledby="diag-checks">
    <h3 id="diag-checks">{t.diagChecksHeading}</h3>
    <ul class="checks">
      {#each capabilities as cap (cap.id)}
        <li data-available={cap.available}>
          <span class="mark" data-ok={cap.available}><Icon name={cap.available ? 'success' : 'warning'} /></span>
          <span class="check">
            <span>{msg('capability.' + cap.id)}</span>
            <span class="source"><code>{cap.source}</code>{#if cap.reason}: {msg('capabilityReason.' + cap.reason)}{/if}</span>
          </span>
          <span class={cap.available ? 'visually-hidden' : 'missing'}>{cap.available ? t.capAvailable : t.capUnavailable}</span>
        </li>
      {/each}
    </ul>
    <p class="hint foot">{t.fieldMatchedBy}: {msg('matchedBy.' + matchedBy)}{#each facts as f (f.label)}{' · '}{f.label}: {f.value}{/each}</p>
  </section>

  {#if phase === 'loading'}
    <p role="status">{t.hostLoading}</p>
  {:else if phase === 'error'}
    <div role="alert" class="error">
      <p>{t.hostError}</p>
      <button type="button" onclick={load}>{t.hostReload}</button>
    </div>
  {:else}
    <div class="pair">
      <section class="panel" aria-labelledby="diag-system">
        <h3 id="diag-system">{t.diagSystemHeading}</h3>
        <div class="inner"><KeyValueList lined items={items(system)} /></div>
      </section>
      <section class="panel" aria-labelledby="diag-software">
        <h3 id="diag-software">{t.diagSoftwareHeading}</h3>
        <div class="inner"><KeyValueList lined items={items(programs)} /></div>
      </section>
    </div>
    {#if listener}
      <section class="panel" aria-labelledby="diag-ports">
        <h3 id="diag-ports">{listener.label}</h3>
        {#if listener.ports.length === 0}
          <p class="inner" data-testid="host-listener">{listener.value ?? t.hostUnknown}</p>
        {:else}
          <table aria-labelledby="diag-ports">
            <thead>
              <tr><th scope="col">{t.diagPort}</th><th scope="col">{t.diagScope}</th><th scope="col">{t.diagOwner}</th></tr>
            </thead>
            <tbody>
              {#each listener.ports as p, i (i)}
                <tr><td class="num port">{p.port}/{p.protocol}</td><td>{p.scope}</td><td>{p.owner}</td></tr>
              {/each}
            </tbody>
          </table>
        {/if}
      </section>
    {/if}
    {#if truncated}<p class="hint">{t.hostTruncated}</p>{/if}
  {/if}
</FoldCard>

<style>
  /* Each part is a frame with a tinted head, so a heading and its content read as one. */
  .panel {
    min-width: 0;
    border: 1px solid var(--color-border);
    border-radius: var(--radius-sm);
    overflow: hidden;
    font-size: var(--text-sm);
  }

  h3 {
    padding: var(--space-1) var(--space-3);
    font-size: var(--text-sm);
    font-weight: var(--weight-semibold);
    color: var(--color-accent-subtle-fg);
    background: var(--color-accent-subtle-bg);
    border-bottom: 1px solid var(--color-border);
  }

  .inner,
  .foot {
    padding: var(--space-1) var(--space-3);
  }

  .pair {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 19rem), 1fr));
    align-items: start;
    gap: var(--space-2);
  }

  .checks {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 19rem), 1fr));
    column-gap: var(--space-4);
    padding-inline: var(--space-3);
  }

  .checks li {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-width: 0;
    padding-block: var(--space-1);
    border-bottom: 1px solid var(--color-border);
  }

  .mark {
    display: inline-flex;
    flex: none;
    color: var(--color-neutral-fg);
  }

  .mark[data-ok='true'] {
    color: var(--color-success-fg);
  }

  .check {
    display: grid;
    flex: 1;
    min-width: 0;
  }

  .source,
  .missing {
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
    overflow-wrap: anywhere;
  }

  .error {
    display: grid;
    gap: var(--space-2);
    justify-items: start;
  }

  table {
    width: 100%;
    border-collapse: collapse;
    text-align: start;
  }

  th,
  td {
    padding: var(--space-1) var(--space-3);
    text-align: start;
    overflow-wrap: anywhere;
  }

  th {
    font-size: var(--text-xs);
    font-weight: var(--weight-semibold);
    color: var(--color-text-secondary);
  }

  .port {
    white-space: nowrap;
  }

  tbody tr {
    border-top: 1px solid var(--color-border);
  }

  tbody tr:nth-child(even) {
    background: var(--color-surface-soft);
  }
</style>
