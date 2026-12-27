<script lang="ts">
  import { withAdmin } from '../../../lib/admin.svelte';
  import { formatBytes, formatDateTime, formatPercent } from '../../../lib/format';
  import { fmt, has, t } from '../../../lib/i18n';
  import { fetchContainerDetails, fetchContainerLog, pluginErrorKey, type ContainerDetails, type ContainerLog } from '../../../lib/plugins.svelte';
  import type { KeyValueItem } from '../../../lib/ui';
  import KeyValueList from '../../KeyValueList.svelte';

  // What a container is set up with and the end of its log (ADR 0019 A21).
  // Both are content of the app: they are read on a click, in the
  // administration mode, and are gone when the dialog closes.
  interface Props {
    plugin: string;
    engine: string;
    container: string;
  }
  let { plugin, engine, container }: Props = $props();

  let details = $state<ContainerDetails | null>(null);
  let log = $state<ContainerLog | null>(null);
  let lines = $state<100 | 500>(100);
  let busy = $state(false);
  let error = $state<string | null>(null);

  const errorText = (code: string): string =>
    has('hostErr.' + code) ? fmt('hostErr.' + code, { object: engine === 'docker' ? 'Docker' : 'Podman' }) : pluginErrorKey(code) === 'plgErrUnknown' ? `${t.plgErrUnknown} (${code})` : t[pluginErrorKey(code)];

  async function read<T>(send: () => Promise<{ ok: true; value: T } | { ok: false; code: string }>): Promise<T | null> {
    busy = true;
    error = null;
    const r = await withAdmin(send, (x) => !x.ok && x.code === 'admin_required');
    busy = false;
    if (r === null) return null;
    if (r.ok) return r.value;
    error = errorText(r.code);
    return null;
  }

  async function showDetails(): Promise<void> {
    details = (await read(() => fetchContainerDetails(plugin, engine, container))) ?? details;
  }

  async function showLog(count: 100 | 500): Promise<void> {
    const got = await read(() => fetchContainerLog(plugin, engine, container, count));
    if (got) {
      log = got;
      lines = count;
    }
  }

  const health: Record<string, string> = $derived({ healthy: t.appsHealthy, unhealthy: t.appsUnhealthy, starting: t.appsStarting });
  const restart: Record<string, string> = $derived({ always: t.appsRestartAlways, 'unless-stopped': t.appsRestartUnless, 'on-failure': t.appsRestartFailure });
  const bytes = (kib: number): string => formatBytes(kib * 1024) ?? t.unavailableValue;
  const port = (p: NonNullable<ContainerDetails['ports']>[number]): string => (p.host ? `${p.host} → ${p.port}/${p.proto}` : fmt('appsPortInside', { port: `${p.port}/${p.proto}` }));

  const items = $derived.by<KeyValueItem[]>(() => {
    const d = details;
    if (!d) return [];
    const networks = [d.network, ...(d.networks ?? [])].filter(Boolean).join(', ');
    return [
      { label: t.appsHealth, value: health[d.health ?? ''] ?? t.appsHealthNone },
      { label: t.appsRestart, value: restart[d.restart ?? ''] ?? t.appsRestartNever, note: d.restarts ? fmt('appsRestarted', { n: d.restarts }) : null },
      ...(d.started ? [{ label: t.appsStarted, value: formatDateTime(d.started) }] : [{ label: t.appsExitCode, value: String(d.exit_code ?? 0), mono: true }]),
      { label: t.appsNetwork, value: networks || null, mono: true },
      { label: t.appsPorts, value: (d.ports ?? []).map(port).join(', ') || t.appsNone, mono: true },
      { label: t.appsMemoryLimit, value: d.memory_limit_kib ? bytes(d.memory_limit_kib) : t.appsNone, mono: true },
      // Podman's use stands in the list and on the settings tab.
      ...(d.memory_kib ? [{ label: t.appsMemoryNow, value: bytes(d.memory_kib), mono: true }] : []),
      ...(d.cpu_percent !== undefined ? [{ label: t.appsCpuNow, value: formatPercent(d.cpu_percent), mono: true }] : []),
    ];
  });
</script>

<h3 class="overline">{t.appsContainer}</h3>
{#if details}
  <div data-testid="apps-container">
    <KeyValueList lined {items} />
    {#if details.mounts?.length}
      <p class="label">{t.appsFolders}</p>
      <ul>
        {#each details.mounts as m (m.path)}
          <li><code>{m.path}</code> {m.write ? t.appsMountWrite : t.appsMountRead}</li>
        {/each}
      </ul>
    {/if}
  </div>
{/if}
{#if log}
  <h3 class="overline">{t.appsLog}</h3>
  {#if log.lines.length === 0}
    <p class="help">{t.appsLogEmpty}</p>
  {:else}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex: a scrolled region is reached with the keyboard -->
    <pre tabindex="0" aria-label={t.appsLog} data-testid="apps-log">{log.lines.join('\n')}</pre>
    <p class="help">{log.cut ? t.appsLogCut + ' ' : ''}{t.appsLogSecrets}</p>
  {/if}
{/if}
{#if error}<p class="error" role="alert">{error}</p>{/if}
<div class="steps">
  <button type="button" disabled={busy} onclick={() => void showDetails()} data-testid="apps-container-read">{details ? t.appsContainerAgain : t.appsContainerShow}</button>
  <button type="button" disabled={busy} onclick={() => void showLog(lines)} data-testid="apps-log-read">{log ? t.appsLogAgain : t.appsLogShow}</button>
  {#if log && lines === 100 && log.lines.length > 0}
    <button type="button" disabled={busy} onclick={() => void showLog(500)} data-testid="apps-log-more">{t.appsLogMore}</button>
  {/if}
</div>

<style>
  .overline {
    margin-top: var(--space-3);
  }

  .label,
  .help {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .error {
    color: var(--color-critical-fg);
  }

  ul {
    margin: 0;
    padding-inline-start: var(--space-4);
    font-size: var(--text-sm);
    overflow-wrap: anywhere;
  }

  pre {
    max-height: 18rem;
    margin: 0;
    padding: var(--space-3);
    overflow: auto;
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
  }

  .steps {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }
</style>
