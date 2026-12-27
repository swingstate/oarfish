<script lang="ts">
  import ActionRow from '../../ActionRow.svelte';
  import Card from '../../Card.svelte';
  import { fmt, t } from '../../../lib/i18n';
  import type { AppLimits } from '../../../lib/plugins.svelte';

  // The settings of apps added from now on: where their data goes (ADR 0019
  // A10), the size of an app's log and the free space a new app needs (A13),
  // the last two each of a closed set.
  interface Props {
    limits: AppLimits;
    /** Where the data goes, in words; null while nothing is chosen. */
    place: string | null;
    busy?: boolean;
    onsave: (limits: AppLimits) => void;
    onplace: () => void;
  }
  let { limits, place, busy = false, onsave, onplace }: Props = $props();

  let log = $state<number | null>(null);
  let free = $state<number | null>(null);
  const logMB = $derived(log ?? limits.log_mb);
  const minFree = $derived(free ?? limits.min_free_gb);
  const changed = $derived(logMB !== limits.log_mb || minFree !== limits.min_free_gb);
</script>

<Card id="apps-limits" title={t.appsLimits} sub={t.appsLimitsNew}>
  <div>
    {#if place !== null}
      <ActionRow title={t.appsPlace} text={place}>
        <button type="button" disabled={busy} onclick={onplace} data-testid="apps-place-change">{t.appsPlaceChange}</button>
      </ActionRow>
    {/if}
    <ActionRow title={t.appsLimitLog} text={t.appsLimitLogHint}>
      <select aria-label={t.appsLimitLog} value={logMB} onchange={(e) => (log = Number(e.currentTarget.value))} data-testid="apps-limit-log">
        {#each [1, 5, 10, 50] as v (v)}<option value={v}>{fmt('appsMiB', { n: String(v) })}</option>{/each}
      </select>
    </ActionRow>
    <ActionRow title={t.appsLimitFree} text={t.appsLimitFreeHint}>
      <select aria-label={t.appsLimitFree} value={minFree} onchange={(e) => (free = Number(e.currentTarget.value))} data-testid="apps-limit-free">
        {#each [1, 2, 5, 10] as v (v)}<option value={v}>{fmt('appsGiB', { n: String(v) })}</option>{/each}
      </select>
    </ActionRow>
  </div>
  {#if changed}
    <div>
      <button type="button" class="primary" disabled={busy} onclick={() => onsave({ log_mb: logMB, min_free_gb: minFree })} data-testid="apps-limits-save">{t.appsPlaceSave}</button>
    </div>
  {/if}
</Card>

<style>
  select {
    width: 7.5rem;
  }
</style>
