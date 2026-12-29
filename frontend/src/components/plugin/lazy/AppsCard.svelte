<script lang="ts">
  import { onMount } from 'svelte';
  import Card from '../../Card.svelte';
  import { appName } from '../../../lib/appTemplates';
  import { formatBytes, formatPercent } from '../../../lib/format';
  import { fmt, t } from '../../../lib/i18n';
  import { dashboardContainers, knownContainers, type Container, type ContainerList, type PluginEntry } from '../../../lib/plugins.svelte';
  import { fetchUsage, type Usage } from '../../../lib/usage';

  // The card "Apps" of the Dashboard (ADR 0019 A14, mockup V3.1): at most four
  // apps, those using most memory, then processor, so that it is not higher than
  // the Hardware card. The list is read once and shown at once from the last
  // visit; the numbers of now follow while the page is in view. Without an app
  // there is no card.
  interface Props {
    plugin: PluginEntry;
    view: string;
    everyMs?: number;
  }
  let { plugin, view, everyMs = 5000 }: Props = $props();

  // svelte-ignore state_referenced_locally
  let list = $state<ContainerList | null>(knownContainers(plugin.id));
  let usage = $state<Usage | null>(null);
  let busy = $state(false);

  onMount(() => {
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let retryTimer: ReturnType<typeof setTimeout> | undefined;
    async function read(): Promise<void> {
      if (document.visibilityState === 'visible') {
        const u = await fetchUsage();
        if (alive && u) usage = u;
      }
      if (alive) timer = setTimeout(() => void read(), everyMs);
    }
    async function load(): Promise<void> {
      const r = await dashboardContainers(plugin.id);
      if (!alive) return;
      if (r.ok && !r.value.engines.some((e) => e.code === 'busy')) {
        busy = false;
        list = r.value;
        if (rows.length > 0) void read();
      } else {
        // Still busy: keep the cached list, show a hint, and retry shortly.
        busy = true;
        retryTimer = setTimeout(() => void load(), 3000);
      }
    }
    void load();
    return () => {
      alive = false;
      clearTimeout(timer);
      clearTimeout(retryTimer);
    };
  });

  const all = $derived((list?.engines ?? []).flatMap((e) => e.rows.map((row) => ({ engine: e.engine === 'docker' ? 'Docker' : 'Podman', row }))));
  const running = $derived(all.filter((a) => a.row.state === 'running').length);
  const rows = $derived(
    all
      .toSorted(
        (a, b) =>
          Number(b.row.state === 'running') - Number(a.row.state === 'running') ||
          (b.row.memory_kib ?? 0) - (a.row.memory_kib ?? 0) ||
          (b.row.cpu_percent ?? 0) - (a.row.cpu_percent ?? 0) ||
          appName(a.row).localeCompare(appName(b.row)),
      )
      .slice(0, 4),
  );

  const stateText = (state: string): string => (state === 'running' ? t.cntRunning : state === 'exited' || state === 'stopped' || state === 'created' ? t.cntStopped : t.cntOther);
  // An app with a second container uses what both use.
  function now(row: Container): { cpu: string; memory: string } {
    const parts = (usage?.containers ?? []).filter((c) => c.id === row.id || c.id === row.part_id || row.part_ids?.includes(c.id));
    const sum = (values: (number | null)[]): number | null => (values.some((v) => v !== null) ? values.reduce<number>((a, v) => a + (v ?? 0), 0) : null);
    const memory = sum(parts.map((p) => p.memory_bytes)) ?? (row.memory_kib ? row.memory_kib * 1024 : null);
    return row.state === 'running' ? { cpu: formatPercent(sum(parts.map((p) => p.cpu_percent))) ?? '–', memory: formatBytes(memory) ?? '–' } : { cpu: '–', memory: '–' };
  }
</script>

<Card id="apps-card" title={t.appsTotal} icon="apps">
  {#snippet aside()}<span class="count" data-testid="apps-card-count">{fmt('appsCardRunning', { running: String(running), all: String(all.length) })}</span>{/snippet}
  {#if rows.length > 0}
    <table>
      <thead>
        <tr>
          <th scope="col">{t.appsName}</th>
          <th scope="col">{t.appsState}</th>
          <th scope="col" class="more">{t.appsEngineName}</th>
          <th scope="col" class="more num">{t.cpuHeading}</th>
          <th scope="col" class="more num">{t.appsMemory}</th>
        </tr>
      </thead>
      <tbody>
        {#each rows as { engine, row } (engine + row.id)}
          {@const use = now(row)}
          <tr data-testid="apps-card-row">
            <th scope="row" class="name" title={appName(row)}>{appName(row)}</th>
            <td><span class="state" class:on={row.state === 'running'}><span class="dot" aria-hidden="true"></span>{stateText(row.state)}</span></td>
            <td class="more secondary">{engine}</td>
            <td class="more num">{use.cpu}</td>
            <td class="more num">{use.memory}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  {:else}
    <p class="secondary empty">{t.cntNone}</p>
  {/if}
  <p class="link"><a href="#/x/{plugin.id}/{view}" data-testid="apps-card-all">{t.appsCardAll}</a></p>
  {#if busy}
    <p class="busy-hint secondary" data-testid="apps-card-busy">{t.appsCardBusy}</p>
  {/if}
</Card>

<style>
  .count {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
    font-weight: var(--weight-semibold);
    white-space: nowrap;
  }

  table {
    width: 100%;
    table-layout: fixed;
    border-collapse: collapse;
  }

  th,
  td {
    padding: var(--space-2) var(--space-2) var(--space-2) 0;
    text-align: start;
    vertical-align: middle;
  }

  thead th {
    padding-top: 0;
    padding-bottom: var(--space-1);
    color: var(--color-text-secondary);
    font-size: var(--text-xs);
    font-weight: var(--weight-semibold);
    letter-spacing: 0.05em;
    text-transform: uppercase;
  }

  thead th:nth-child(2) {
    width: 6.5rem;
  }

  thead th:nth-child(3) {
    width: 5.5rem;
  }

  thead th:nth-child(4) {
    width: 4.5rem;
  }

  thead th:nth-child(5) {
    width: 8.5rem;
  }

  tbody tr + tr {
    border-top: 1px solid var(--color-border);
  }

  th.num,
  td.num {
    padding-right: 0;
    text-align: end;
    font-variant-numeric: tabular-nums;
  }

  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: var(--weight-semibold);
  }

  .state {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }

  .state.on {
    color: var(--color-success-fg);
  }

  .dot {
    flex: none;
    width: 0.4375rem;
    height: 0.4375rem;
    border-radius: 50%;
    background: currentColor;
  }

  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }

  .link {
    margin-top: auto;
  }

  .link a {
    display: inline-flex;
    align-items: center;
    min-height: var(--target-min);
    font-size: var(--text-sm);
    font-weight: var(--weight-semibold);
    text-decoration: none;
  }

  .link a:hover {
    text-decoration: underline;
  }

  .busy-hint {
    margin-top: var(--space-1);
    font-size: var(--text-xs);
    font-style: italic;
  }

  .empty {
    font-size: var(--text-sm);
    padding: var(--space-2) 0;
  }

  /* A low laptop window: closer rows, so that the Dashboard fits without scrolling. */
  @media (min-width: 60rem) and (max-height: 56rem) {
    th,
    td {
      padding-block: 0.1875rem;
    }
  }

  /* A narrow card shows the name and the state, as the mockup does. */
  @media (max-width: 40rem) {
    .more {
      display: none;
    }

    thead {
      display: none;
    }

    tbody td:nth-child(2) {
      width: 6.5rem;
      text-align: end;
    }
  }
</style>
