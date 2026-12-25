<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../../Badge.svelte';
  import Card from '../../Card.svelte';
  import Meter from '../../Meter.svelte';
  import { formatBytes, formatPercent } from '../../../lib/format';
  import { fmt, t } from '../../../lib/i18n';
  import { fetchContainerSizes, type Container, type ContainerSize, type PluginEntry } from '../../../lib/plugins.svelte';
  import { fetchUsage, type ContainerUsage, type Usage } from '../../../lib/usage';

  // What the apps of Podman use (ADR 0019 A16): processor and memory now, read
  // while this is shown, and the room on the disk, added up once.
  interface Props {
    plugin: PluginEntry;
    rows: Container[];
    /** Containers of Docker are there; Oarfish does not measure them. */
    docker?: boolean;
    everyMs?: number;
    onopen: (row: Container) => void;
  }
  let { plugin, rows, docker = false, everyMs = 3000, onopen }: Props = $props();

  let usage = $state<Usage | null>(null);
  let sizes = $state<Map<string, ContainerSize> | null>(null);
  let measuring = $state(true);

  onMount(() => {
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    async function read(): Promise<void> {
      if (document.visibilityState === 'visible') {
        const u = await fetchUsage();
        if (alive && u) usage = u;
      }
      if (alive) timer = setTimeout(() => void read(), everyMs);
    }
    void read();
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  });

  // Added up again only when an app came or went.
  const ids = $derived(rows.map((r) => r.id).sort().join());
  $effect(() => {
    if (ids === '') return;
    let current = true;
    measuring = true;
    void fetchContainerSizes(plugin.id).then((r) => {
      if (!current) return;
      sizes = r.ok ? new Map(r.value.map((s) => [s.id, s])) : null;
      measuring = false;
    });
    return () => (current = false);
  });

  const sum = (values: (number | null | undefined)[]): number | null => {
    const known = values.filter((v): v is number => typeof v === 'number');
    return known.length === 0 ? null : known.reduce((a, b) => a + b, 0);
  };
  const live = $derived(new Map((usage?.containers ?? []).map((c): [string, ContainerUsage] => [c.id, c])));
  const apps = $derived(
    rows.map((row) => {
      const parts = [row.id, row.part_id].flatMap((id) => (id && live.has(id) ? [live.get(id)!] : []));
      const size = sizes?.get(row.id);
      const app = size ? size.app_kib * 1024 : null;
      const data = size?.data_kib === undefined ? null : size.data_kib * 1024;
      return {
        row,
        running: row.state === 'running',
        cpu: sum(parts.map((p) => p.cpu_percent)),
        memory: sum(parts.map((p) => p.memory_bytes)),
        // A limit counts only when every part has one.
        limit: parts.length > 0 && parts.every((p) => p.memory_limit_bytes !== null) ? sum(parts.map((p) => p.memory_limit_bytes)) : null,
        app,
        data,
        disk: sum([app, data]),
      };
    }),
  );
  const total = $derived({
    cpu: sum(apps.map((a) => a.cpu)),
    memory: sum(apps.map((a) => a.memory)),
    disk: sum(apps.map((a) => a.disk)),
  });
  const share = (part: number | null, whole: number | null | undefined): number | null => (part === null || !whole ? null : Math.min(100, (part / whole) * 100));
  const level = (value: number | null) => (value === null || value < 80 ? 'ok' : value < 95 ? 'relevant' : 'critical');
  const bytes = (v: number | null): string => formatBytes(v) ?? '–';
  const diskText = (v: number | null): string => (v === null && measuring && rows.length > 0 ? t.appsMeasuring : bytes(v));
  const nameOf = (row: Container): string => row.own ?? (row.name || row.id.slice(0, 12));
</script>

{#snippet meter(name: string, what: string, value: number | null)}
  <Meter {value} label="{name}: {what}" level={level(value)} />
{/snippet}

<Card id="apps-use" title={t.appsUse}>
  {#if apps.length === 0}
    <p class="secondary">{t.appsUseNone}</p>
  {:else}
    <table>
      <thead>
        <tr>
          <th scope="col"><span class="visually-hidden">{t.appsTotal}</span></th>
          <th scope="col">{t.cpuHeading}</th>
          <th scope="col">{t.memHeading}</th>
          <th scope="col">{t.appsDisk}</th>
        </tr>
      </thead>
      <tbody>
        {#each apps as a (a.row.id)}
          {@const used = share(a.memory, a.limit)}
          <tr data-testid="apps-use-row">
            <th scope="row">
              <span class="app">
                <button type="button" class="name" title={t.appsDetails} onclick={() => onopen(a.row)}>{nameOf(a.row)}</button>
                {#if !a.running}<Badge tone="warning">{t.cntStopped}</Badge>{/if}
              </span>
            </th>
            <td>
              <span class="label">{t.cpuHeading}</span>
              <span class="value">
                <strong class="num">{formatPercent(a.cpu) ?? '–'}</strong>
                {#if a.running}{@render meter(nameOf(a.row), t.cpuHeading, a.cpu)}{/if}
              </span>
            </td>
            <td>
              <span class="label">{t.memHeading}</span>
              <span class="value">
                <span><strong class="num">{bytes(a.memory)}</strong>{#if a.limit !== null}<span class="secondary more">{' '}{fmt('ofTotal', { total: bytes(a.limit) })}</span>{/if}</span>
                {#if a.running}{@render meter(nameOf(a.row), t.memHeading, used)}{/if}
              </span>
            </td>
            <td>
              <span class="label">{t.appsDisk}</span>
              <strong class="num">{diskText(a.disk)}</strong>
              {#if a.data !== null}<span class="secondary num more">{fmt('appsDiskParts', { data: bytes(a.data) })}</span>{/if}
            </td>
          </tr>
        {/each}
      </tbody>
      <tfoot>
        <tr>
          <th scope="row">{t.appsUseAll}</th>
          <td><span class="label">{t.cpuHeading}</span><strong class="num">{formatPercent(total.cpu) ?? '–'}</strong></td>
          <td>
            <span class="label">{t.memHeading}</span>
            <strong class="num">{bytes(total.memory)}</strong>
            {#if usage?.memory_total_bytes}<span class="secondary more">{fmt('ofTotal', { total: bytes(usage.memory_total_bytes) })}</span>{/if}
          </td>
          <td><span class="label">{t.appsDisk}</span><strong class="num" data-testid="apps-disk-total">{diskText(total.disk)}</strong></td>
        </tr>
      </tfoot>
    </table>
  {/if}
  {#if docker}<p class="secondary">{t.appsUseDocker}</p>{/if}
</Card>

<style>
  p {
    margin: 0;
  }

  table {
    width: 100%;
    table-layout: fixed;
    border-collapse: collapse;
  }

  th,
  td {
    padding: var(--space-1) var(--space-6) var(--space-1) 0;
    text-align: start;
    vertical-align: middle;
  }

  th:last-child,
  td:last-child {
    padding-inline-end: 0;
  }

  thead th {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
    font-weight: var(--weight-regular);
  }

  thead th:nth-child(1) {
    width: 24%;
  }

  thead th:nth-child(2) {
    width: 18%;
  }

  tbody tr,
  tfoot tr {
    height: 2.125rem;
    border-top: 1px solid var(--color-border);
  }

  tbody th,
  tfoot th {
    font-weight: var(--weight-semibold);
  }

  .app {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-width: 0;
  }

  .name {
    min-height: 0;
    padding: 0;
    font-weight: inherit;
    text-align: start;
    text-decoration: underline;
    text-decoration-color: var(--color-border-strong, currentColor);
    text-underline-offset: 0.2em;
    overflow-wrap: anywhere;
    background: none;
    border: 0;
    border-radius: var(--radius-sm);
  }

  /* The number and its bar in one line. */
  .value {
    display: grid;
    grid-template-columns: minmax(3rem, max-content) minmax(2.5rem, 1fr);
    align-items: center;
    gap: var(--space-3);
  }

  td:nth-child(3) .value {
    grid-template-columns: 11.5rem minmax(2.5rem, 1fr);
  }

  .label {
    display: none;
  }

  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }

  @media (max-width: 64rem) {
    .more {
      display: none;
    }

    td:nth-child(3) .value {
      grid-template-columns: 5.5rem minmax(2.5rem, 1fr);
    }
  }

  /* A phone: the name above its three values. */
  @media (max-width: 40rem) {
    table,
    tbody,
    tfoot {
      display: block;
    }

    thead {
      display: none;
    }

    tbody tr,
    tfoot tr {
      display: grid;
      grid-template-columns: 1fr 1.4fr 1.2fr;
      gap: 0 var(--space-3);
      height: auto;
      padding: var(--space-2) 0;
    }

    th,
    td {
      padding: 0;
    }

    tbody th,
    tfoot th {
      grid-column: 1 / -1;
    }

    .label {
      display: block;
      color: var(--color-text-secondary);
      font-size: var(--text-xs);
    }

    .value,
    td:nth-child(3) .value {
      grid-template-columns: 1fr;
      gap: var(--space-1);
    }
  }
</style>
