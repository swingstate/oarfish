<script lang="ts">
  import type { Snippet } from 'svelte';
  import { driveLine, driveState, placeOfDrive, type Drive, type DriveArray, type Health, type Use } from '../../lib/drives';
  import { formatPercent } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import type { IconName } from '../../lib/icons';
  import Icon from '../Icon.svelte';
  import Meter from '../Meter.svelte';
  import StateWord from './StateWord.svelte';

  interface Props {
    drive: Drive;
    arrays: DriveArray[];
    health: Health | undefined;
    use: Use | null;
    /** The button and the menu of the row. */
    actions?: Snippet;
    /** A line below: where it is mounted, or a warning. */
    children?: Snippet;
  }
  let { drive, arrays, health, use, actions, children }: Props = $props();

  const icons: Record<string, IconName> = { nvme: 'nvme', usb: 'usb', sd: 'card', emmc: 'card' };
  const place = $derived(placeOfDrive(drive));
  const line = $derived(driveLine(drive, health));
</script>

<li class="row" data-place={place} data-testid="drive-{drive.name}">
  <span class="mark"><Icon name={icons[drive.kind] ?? 'drive'} /></span>
  <div class="main">
    <div class="name">
      <h3 class="num">{drive.name}</h3>
      {#if place === 'system'}<span class="lock" title={t.drvLocked}><Icon name="lock" /><span class="visually-hidden">{t.drvLocked}</span></span>{/if}
      <StateWord {...driveState(drive, arrays)} />
    </div>
    <p class="line" title={line} data-testid="line-{drive.name}">{line}</p>
    {@render children?.()}
  </div>
  {#if use}
    <div class="use">
      <Meter value={use.percent} level={use.level} label="{t.drvUsed} {drive.name}" />
      <span class="num">{formatPercent(use.percent)}</span>
    </div>
  {/if}
  {#if actions}<div class="actions">{@render actions()}</div>{/if}
</li>

<style>
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2) var(--space-3);
    padding-block: var(--space-2);
  }
  .row + :global(.row) {
    border-top: 1px solid var(--color-border);
  }
  .mark {
    display: inline-flex;
    flex: none;
    padding: 0.45rem;
    color: var(--color-neutral-fg);
    background: var(--color-neutral-bg);
    border-radius: var(--radius-md);
  }
  .row[data-place='active'] .mark {
    color: var(--color-accent-subtle-fg);
    background: var(--color-accent-subtle-bg);
  }
  .row[data-place='system'] .mark {
    color: var(--color-information-fg);
    background: var(--color-information-bg);
  }
  .row[data-place='off'] .mark {
    color: var(--color-critical-fg);
    background: var(--color-critical-bg);
  }
  .main {
    flex: 1 1 11rem;
    min-width: 0;
  }
  .name {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0 var(--space-2);
  }
  h3 {
    font-size: var(--text-md);
    font-weight: var(--weight-semibold);
  }
  .lock {
    display: inline-flex;
    font-size: var(--text-sm);
    color: var(--color-information-fg);
  }
  .line {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
    overflow-wrap: anywhere;
  }
  .use {
    display: flex;
    flex: 0 1 7.5rem;
    align-items: center;
    gap: var(--space-2);
    font-size: var(--text-sm);
  }
  .use .num {
    min-width: 2.75rem;
    text-align: end;
  }
  .actions {
    display: flex;
    flex: none;
    align-items: center;
    gap: var(--space-1);
    margin-inline-start: auto;
  }
  /* Phone: the bar below, over the whole row. */
  @media (max-width: 39.999rem) {
    .main {
      flex-basis: 8rem;
    }
    .use {
      order: 1;
      flex: 1 0 100%;
    }
  }
</style>
