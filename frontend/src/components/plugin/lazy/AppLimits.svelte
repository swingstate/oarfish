<script lang="ts">
  import Card from '../../Card.svelte';
  import { fmt, t } from '../../../lib/i18n';
  import type { AppLimits } from '../../../lib/plugins.svelte';

  // The limits of apps added from now on (ADR 0019 A13): the size of an app's
  // log and the free space a new app needs, each of a closed set.
  interface Props {
    limits: AppLimits;
    busy?: boolean;
    onsave: (limits: AppLimits) => void;
  }
  let { limits, busy = false, onsave }: Props = $props();

  let log = $state<number | null>(null);
  let free = $state<number | null>(null);
  const logMB = $derived(log ?? limits.log_mb);
  const minFree = $derived(free ?? limits.min_free_gb);
  const changed = $derived(logMB !== limits.log_mb || minFree !== limits.min_free_gb);
</script>

<Card id="apps-limits" title={t.appsLimits}>
  <label>{t.appsLimitLog}
    <select value={logMB} onchange={(e) => (log = Number(e.currentTarget.value))} data-testid="apps-limit-log">
      {#each [1, 5, 10, 50] as v (v)}<option value={v}>{fmt('appsMiB', { n: String(v) })}</option>{/each}
    </select>
  </label>
  <label>{t.appsLimitFree}
    <select value={minFree} onchange={(e) => (free = Number(e.currentTarget.value))} data-testid="apps-limit-free">
      {#each [1, 2, 5, 10] as v (v)}<option value={v}>{fmt('appsGiB', { n: String(v) })}</option>{/each}
    </select>
  </label>
  <p class="secondary">{t.appsLimitsNew}</p>
  <div class="buttons">
    <button type="button" class="primary" disabled={busy || !changed} onclick={() => onsave({ log_mb: logMB, min_free_gb: minFree })} data-testid="apps-limits-save">{t.appsPlaceSave}</button>
  </div>
</Card>

<style>
  label {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }
</style>
