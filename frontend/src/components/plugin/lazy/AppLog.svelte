<script lang="ts">
  import { formatDateTime } from '../../../lib/format';
  import { fmt, t } from '../../../lib/i18n';
  import type { ContainerDetails, ContainerLog } from '../../../lib/plugins.svelte';
  import type { KeyValueItem } from '../../../lib/ui';
  import KeyValueList from '../../KeyValueList.svelte';

  // The tab "Protokoll" of the window of an app: how the container runs, and the
  // end of what it wrote (ADR 0019 A21). Both are gone when the window closes.
  interface Props {
    details: ContainerDetails | null;
    log: ContainerLog | null;
    lines: 100 | 500;
    busy: boolean;
    onread: (lines: 100 | 500) => void;
  }
  let { details, log, lines, busy, onread }: Props = $props();

  const health: Record<string, string> = { healthy: t.appsHealthy, unhealthy: t.appsUnhealthy, starting: t.appsStarting };
  const restart: Record<string, string> = { always: t.appsRestartAlways, 'unless-stopped': t.appsRestartUnless, 'on-failure': t.appsRestartFailure };

  const facts = $derived.by<[KeyValueItem[], KeyValueItem[]] | null>(() => {
    const d = details;
    if (!d) return null;
    return [
      [
        d.started ? { label: t.appsStarted, value: formatDateTime(d.started) } : { label: t.appsExitCode, value: String(d.exit_code ?? 0), mono: true },
        { label: t.appsHealth, value: health[d.health ?? ''] ?? t.appsHealthNone },
      ],
      [
        { label: t.appsRestart, value: restart[d.restart ?? ''] ?? t.appsRestartNever, note: d.restarts ? fmt('appsRestarted', { n: d.restarts }) : null },
        { label: t.appsNetwork, value: [d.network, ...(d.networks ?? [])].filter(Boolean).join(', ') || null, mono: true },
      ],
    ];
  });

  // The newest lines are the ones that matter.
  let box: HTMLElement | undefined = $state();
  $effect(() => {
    if (log && box) box.scrollTop = box.scrollHeight;
  });
</script>

<div class="tab">
  {#if facts}
    <div class="columns" data-testid="apps-container">
      {#each facts as items, i (i)}<KeyValueList lined {items} />{/each}
    </div>
  {/if}
  {#if log}
    {#if log.lines.length === 0}
      <p class="help grow">{t.appsLogEmpty}</p>
    {:else}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex: a scrolled region is reached with the keyboard -->
      <pre tabindex="0" aria-label={t.appsLog} bind:this={box} data-testid="apps-log">{log.lines.join('\n')}</pre>
    {/if}
    <div class="foot">
      <button type="button" disabled={busy} onclick={() => onread(lines)} data-testid="apps-log-read">{t.appsReload}</button>
      {#if lines === 100 && log.lines.length > 0}<button type="button" disabled={busy} onclick={() => onread(500)} data-testid="apps-log-more">{t.appsLogMore}</button>{/if}
      {#if log.lines.length > 0}<span class="help">{log.cut ? t.appsLogCut + ' ' : ''}{t.appsLogSecrets}</span>{/if}
    </div>
  {/if}
</div>

<style>
  .tab {
    display: flex;
    flex: 1;
    flex-direction: column;
    gap: var(--space-3);
    min-height: 0;
  }

  .columns {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 0 var(--space-6);
  }

  @media (min-width: 48rem) {
    .columns {
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    }
  }

  pre {
    flex: 1;
    min-height: 8rem;
    margin: 0;
    padding: var(--space-3);
    overflow: auto;
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    background: var(--color-surface-soft);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
  }

  .grow {
    flex: 1;
  }

  .foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2) var(--space-3);
  }

  .help {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  @media (max-width: 39.999rem) {
    pre {
      max-height: 50dvh;
    }
  }
</style>
