<script lang="ts">
  import { onMount } from 'svelte';
  import Card from '../Card.svelte';
  import EmptyState from '../EmptyState.svelte';
  import { formatBytes, formatPercent } from '../../lib/format';
  import { fmt, t } from '../../lib/i18n';
  import { fetchProcessList, type ProcessList, type ProcessRow } from '../../lib/processList';

  // ORB-PRC-001, docs/UI.md, "Activity page". Read every 3 s while the page is
  // seen. A process is not ended here: that goes through its service or app.
  const pollMs = 3000;
  const shownRows = 15;

  let list = $state<ProcessList | null>(null);
  let failed = $state(false);
  let sort = $state<'cpu_percent' | 'memory_bytes'>('cpu_percent');
  let timer: ReturnType<typeof setTimeout> | undefined;
  let alive = true;

  async function read(): Promise<void> {
    if (!document.hidden) {
      const r = await fetchProcessList();
      if (!alive) return;
      if (r) list = r;
      failed = r === null;
    }
    if (alive) timer = setTimeout(() => void read(), pollMs);
  }

  onMount(() => {
    void read();
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  });

  const rows = $derived([...(list?.processes ?? [])].sort((a, b) => (b[sort] ?? 0) - (a[sort] ?? 0)).slice(0, shownRows));
  const largest = $derived(Math.max(1, ...rows.map((r) => r.memory_bytes)));

  function owner(p: ProcessRow): string {
    if (p.kind === 'service') return p.unit.replace(/\.service$/, '');
    if (p.kind === 'container') return t.actOwnerContainer;
    if (p.kind === 'session') return t.actOwnerSession;
    return t.actOwnerSystem;
  }
</script>

<div data-testid="activity-processes">
  {#if list === null}
    <EmptyState icon={failed ? 'warning' : 'clock'} tone={failed ? 'warning' : undefined} title={failed ? t.actProcError : t.actProcLoading} role={failed ? 'alert' : 'status'} />
  {:else}
    <Card id="processes" title={t.actTabProcesses} plain>
      <div class="scroll fill">
        <table>
          <thead>
            <tr>
              <th scope="col">{t.procName}</th>
              <th scope="col">{t.actOwner}</th>
              <th scope="col">{t.actUser}</th>
              <th scope="col" class="r">PID</th>
              <th scope="col" class="r" aria-sort={sort === 'cpu_percent' ? 'descending' : 'none'}>
                <button type="button" onclick={() => (sort = 'cpu_percent')} data-testid="proc-sort-cpu">{t.cpuHeading}</button>
              </th>
              <th scope="col" class="r" aria-sort={sort === 'memory_bytes' ? 'descending' : 'none'}>
                <button type="button" onclick={() => (sort = 'memory_bytes')} data-testid="proc-sort-mem">{t.memHeading}</button>
              </th>
              <th scope="col" class="meter" aria-hidden="true"></th>
            </tr>
          </thead>
          <tbody>
            {#each rows as p (p.pid)}
              <tr data-testid="proc-row">
                <td><code>{p.name}</code></td>
                <td class="quiet">{owner(p)}</td>
                <td>{p.user || '–'}</td>
                <td class="r num">{p.pid}</td>
                <td class="r num">{p.cpu_percent === null ? '–' : formatPercent(p.cpu_percent)}</td>
                <td class="r num">{formatBytes(p.memory_bytes)}</td>
                <td class="meter" aria-hidden="true"><svg viewBox="0 0 100 4" preserveAspectRatio="none"><rect width={(100 * p.memory_bytes) / largest} height="4" /></svg></td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
      <p class="hint" data-testid="proc-count">{fmt('actProcShown', { shown: rows.length, total: list.total })}</p>
    </Card>
  {/if}
</div>

<style>
  .scroll {
    overflow-x: auto;
  }

  table {
    width: 100%;
    border-collapse: collapse;
    font-size: var(--text-sm);
  }

  th,
  td {
    padding: 0.25rem var(--space-3) 0.25rem 0;
    text-align: start;
    white-space: nowrap;
  }

  td {
    border-top: 1px solid var(--color-border);
  }

  th {
    font-weight: var(--weight-semibold);
    color: var(--color-text-secondary);
  }

  .r {
    text-align: end;
  }

  th button {
    min-height: var(--target-min);
    padding: 0;
    font: inherit;
    color: inherit;
    background: transparent;
    border: 0;
  }

  th[aria-sort='descending'] button {
    color: var(--color-accent-subtle-fg);
    text-decoration: underline;
  }

  .quiet {
    color: var(--color-text-secondary);
  }

  code {
    font-weight: var(--weight-semibold);
  }

  .meter {
    width: 8rem;
    padding-inline-end: 0;
  }

  svg {
    display: block;
    width: 100%;
    height: 0.3125rem;
    background: var(--color-surface-muted);
    border-radius: var(--radius-full);
    fill: var(--color-accent);
  }

  @media (max-width: 40rem) {
    .meter {
      display: none;
    }
  }
</style>
