<script lang="ts">
  import { appName } from '../../../lib/appTemplates';
  import { formatBytes, formatPercent } from '../../../lib/format';
  import { fmt, t } from '../../../lib/i18n';
  import { fetchContainers, type Container } from '../../../lib/plugins.svelte';
  import { pluginCost } from '../../../lib/pluginUsage';
  import type { Usage } from '../../../lib/usage';

  // The memory and processor share of one plugin (ADR 0031 M12); the
  // containers can be opened per app. The names are read only when opened.
  interface Props {
    id: string;
    usage: Usage | null;
  }
  let { id, usage }: Props = $props();

  const cost = $derived(pluginCost(id, usage));
  const bytes = (n: number | null): string => (n === null ? null : formatBytes(n)) ?? t.costAbsent;
  const percent = (n: number | null): string => (n === null ? null : formatPercent(n)) ?? '–';

  let apps = $state<Container[] | null>(null);
  async function open(event: Event): Promise<void> {
    if (!(event.currentTarget as HTMLDetailsElement).open || apps) return;
    const r = await fetchContainers(id);
    if (r.ok) apps = r.value.engines.filter((e) => e.engine === 'podman').flatMap((e) => e.rows);
  }
  const live = $derived(new Map((usage?.containers ?? []).map((c) => [c.id, c])));
  const perApp = $derived(
    (apps ?? [])
      .filter((a) => a.state === 'running')
      .map((a) => {
        const parts = [a.id, ...(a.part_id ? [a.part_id] : []), ...(a.part_ids ?? [])].map((p) => live.get(p));
        return { id: a.id, name: appName(a), memory: parts.some((p) => p?.memory_bytes == null) ? null : parts.reduce((n, p) => n + (p?.memory_bytes ?? 0), 0) };
      }),
  );
</script>

{#if cost === 'part'}
  <p class="cost" data-testid="plg-cost-{id}">{t.costPart}</p>
{:else if cost && usage}
  <p class="cost" data-testid="plg-cost-{id}">
    {fmt('costNow', { memory: (cost.estimated && cost.memory !== null ? t.costAbout + ' ' : '') + bytes(cost.memory), cpu: percent(cost.cpu) })}
  </p>
  {#if id === 'containers' && usage.containers && usage.containers.length > 0}
    <details class="cost" ontoggle={open}>
      <summary>{t.costPerApp}</summary>
      <ul>
        {#each perApp as a (a.id)}
          <li>{a.name}: {bytes(a.memory)}</li>
        {/each}
      </ul>
    </details>
  {/if}
{/if}

<style>
  .cost {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }
  ul {
    margin: 0;
    padding-inline-start: 1.25rem;
  }
</style>
