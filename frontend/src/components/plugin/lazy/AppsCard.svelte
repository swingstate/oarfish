<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../../Badge.svelte';
  import Card from '../../Card.svelte';
  import { formatBytes, formatPercent } from '../../../lib/format';
  import { fmt, t } from '../../../lib/i18n';
  import { fetchContainers, type Container, type PluginEntry } from '../../../lib/plugins.svelte';

  // The card "Apps" of the Dashboard (ADR 0019 A14): at most four containers,
  // those using most memory, then processor, so that it is not higher than the
  // Hardware card. Read once; without a container there is no card.
  interface Props {
    plugin: PluginEntry;
    view: string;
  }
  let { plugin, view }: Props = $props();

  let rows = $state<Container[]>([]);
  let total = $state(0);

  onMount(async () => {
    const r = await fetchContainers(plugin.id);
    if (!r.ok) return;
    const all = r.value.engines.flatMap((e) => e.rows);
    total = all.length;
    rows = all
      .sort(
        (a, b) =>
          Number(b.state === 'running') - Number(a.state === 'running') ||
          (b.memory_kib ?? 0) - (a.memory_kib ?? 0) ||
          (b.cpu_percent ?? 0) - (a.cpu_percent ?? 0) ||
          a.name.localeCompare(b.name),
      )
      .slice(0, 4);
  });

  const stateText = (state: string): string => (state === 'running' ? t.cntRunning : state === 'exited' || state === 'stopped' || state === 'created' ? t.cntStopped : t.cntOther);
  const used = (row: Container): string =>
    [row.memory_kib ? formatBytes(row.memory_kib * 1024) : null, row.cpu_percent ? fmt('appsCardCpu', { value: formatPercent(row.cpu_percent) ?? '' }) : null]
      .filter(Boolean)
      .join(' · ');
</script>

{#if rows.length > 0}
  <Card id="apps-card" title={t.appsTotal}>
    <ul>
      {#each rows as row (row.id)}
        <li data-testid="apps-card-row">
          <span class="name">{row.own ?? (row.name || row.id.slice(0, 12))}</span>
          <span class="secondary">{used(row)}</span>
          <Badge tone={row.state === 'running' ? 'success' : 'warning'}>{stateText(row.state)}</Badge>
        </li>
      {/each}
    </ul>
    <p><a href="#/x/{plugin.id}/{view}" data-testid="apps-card-all">{fmt('appsCardAll', { n: String(total) })}</a></p>
  </Card>
{/if}

<style>
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  li {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-1) var(--space-3);
    padding: var(--space-1) 0;
  }

  li + li {
    border-top: 1px solid var(--color-border);
  }

  .name {
    flex: 1 1 8rem;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: var(--weight-semibold);
  }

  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }
</style>
