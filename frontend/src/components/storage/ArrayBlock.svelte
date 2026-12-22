<script lang="ts">
  import type { Snippet } from 'svelte';
  import { arrayName, arrayState, fsText, levelText, sizeText, type DriveArray, type Use } from '../../lib/drives';
  import { formatPercent } from '../../lib/format';
  import { fmt, t } from '../../lib/i18n';
  import type { ArrayState } from '../../lib/metrics';
  import Badge from '../Badge.svelte';
  import Meter from '../Meter.svelte';
  import MountLink from './MountLink.svelte';
  import StateWord from './StateWord.svelte';

  interface Props {
    array: DriveArray;
    live: ArrayState | null;
    use: Use | null;
    actions: Snippet;
  }
  let { array, live, use, actions }: Props = $props();
  const state = $derived(arrayState(array, live));
</script>

<div class="array" data-testid="array-{array.name}">
  <div class="head">
    <div class="names">
      <div class="name">
        <h3>{arrayName(array)}</h3>
        <Badge>{levelText(array.level)}</Badge>
        <StateWord text={state.text} tone={state.tone} />
      </div>
      <p class="sub">
        {#if array.volume}{fsText(array.volume.fs)}{#if array.volume.mount}{' · '}<MountLink volume={array.volume} />{:else}{' · '}{t['drvState.available']}{/if}{:else}{sizeText(array.size)}{/if}
      </p>
    </div>
    <div class="actions">{@render actions()}</div>
  </div>
  {#if use}
    <Meter value={use.percent} level={use.level} label="{t.drvUsed} {arrayName(array)}" />
    <p class="sub num">{fmt('drvArrayUse', { used: sizeText(use.used), total: sizeText(use.total), percent: formatPercent(use.percent) ?? '' })}</p>
  {/if}
</div>

<style>
  .array {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
    padding-block: var(--space-1) var(--space-2);
  }
  .head,
  .name,
  .actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-1) var(--space-2);
    min-width: 0;
  }
  .head {
    justify-content: space-between;
  }
  .names {
    min-width: 0;
  }
  h3 {
    font-size: var(--text-md);
    font-weight: var(--weight-bold);
    overflow-wrap: anywhere;
  }
  .sub {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
    overflow-wrap: anywhere;
  }
</style>
