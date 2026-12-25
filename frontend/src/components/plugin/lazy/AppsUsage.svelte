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
  }
  let { plugin, rows, docker = false, everyMs = 3000 }: Props = $props();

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
  const nameOf = (row: Container): string => row.name || row.id.slice(0, 12);
</script>

<div class="tiles">
  <Card id="apps-use-cpu" title={t.cpuHeading} tile>
    <p class="big num">{formatPercent(total.cpu) ?? '–'}</p>
    <p class="secondary">{t.appsUseAll}</p>
  </Card>
  <Card id="apps-use-memory" title={t.memHeading} tile>
    <p class="big num">{bytes(total.memory)}</p>
    <p class="secondary">{usage?.memory_total_bytes ? fmt('ofTotal', { total: bytes(usage.memory_total_bytes) }) : t.appsUseAll}</p>
  </Card>
  <Card id="apps-use-disk" title={t.appsDisk} tile>
    <p class="big num" data-testid="apps-disk-total">{diskText(total.disk)}</p>
    <p class="secondary">{t.appsUseAll}</p>
  </Card>
</div>

<Card id="apps-use" title={t.appsUse}>
  {#if apps.length === 0}
    <p class="secondary">{t.appsUseNone}</p>
  {:else}
    <ul>
      {#each apps as a (a.row.id)}
        {@const used = share(a.memory, a.limit)}
        <li data-testid="apps-use-row">
          <div class="app">
            <span class="name">{nameOf(a.row)}</span>
            <Badge tone={a.running ? 'success' : 'warning'}>{a.running ? t.cntRunning : t.cntStopped}</Badge>
          </div>
          <div class="value">
            <span class="secondary">{t.cpuHeading}</span>
            <strong class="num">{formatPercent(a.cpu) ?? '–'}</strong>
            <Meter value={a.cpu} label="{nameOf(a.row)}: {t.cpuHeading}" level={level(a.cpu)} />
          </div>
          <div class="value">
            <span class="secondary">{t.memHeading}</span>
            <span><strong class="num">{bytes(a.memory)}</strong>{#if a.limit !== null}<span class="secondary">{' '}{fmt('ofTotal', { total: bytes(a.limit) })}</span>{/if}</span>
            <Meter value={used} label="{nameOf(a.row)}: {t.memHeading}" level={level(used)} />
          </div>
          <div class="value">
            <span class="secondary">{t.appsDisk}</span>
            <strong class="num">{diskText(a.disk)}</strong>
            {#if a.data !== null}<span class="secondary num">{fmt('appsDiskParts', { app: bytes(a.app), data: bytes(a.data) })}</span>{/if}
          </div>
        </li>
      {/each}
    </ul>
  {/if}
  {#if docker}<p class="secondary">{t.appsUseDocker}</p>{/if}
</Card>

<style>
  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 11rem), 1fr));
    gap: var(--grid-gap);
  }

  .big {
    font-size: var(--text-xl);
    font-weight: var(--weight-bold);
  }

  p {
    margin: 0;
  }

  ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  li {
    display: grid;
    grid-template-columns: minmax(0, 1.2fr) repeat(3, minmax(0, 1fr));
    gap: var(--space-2) var(--space-6);
    padding: var(--space-3) 0;
  }

  li + li {
    border-top: 1px solid var(--color-border);
  }

  .app {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    align-self: center;
    gap: var(--space-1) var(--space-2);
    min-width: 0;
  }

  .name {
    font-weight: var(--weight-semibold);
    overflow-wrap: anywhere;
  }

  .value {
    display: grid;
    align-content: start;
    gap: var(--space-1);
    min-width: 0;
  }

  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }

  @media (max-width: 48rem) {
    li {
      grid-template-columns: repeat(auto-fit, minmax(min(100%, 8.5rem), 1fr));
      gap: var(--space-3) var(--space-4);
    }

    .app {
      grid-column: 1 / -1;
    }
  }
</style>
