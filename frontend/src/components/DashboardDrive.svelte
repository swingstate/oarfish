<script lang="ts">
  import { mountText, readDriveNames } from '../lib/driveNames.svelte';
  import { t, fmt } from '../lib/i18n';
  import { formatBytes } from '../lib/format';
  import type { Storage } from '../lib/metrics';
  import Dialog from './Dialog.svelte';
  import Icon from './Icon.svelte';

  // The gear of the storage tile of the Dashboard (D-C193): which file system
  // the tile shows. The choice is a matter of this browser, like the theme.
  interface Props {
    drives: Storage[];
    shown: string;
    onpick: (mount: string) => void;
  }
  let { drives, shown, onpick }: Props = $props();

  let open = $state(false);
  let picked = $state('');

  function start(): void {
    void readDriveNames();
    picked = shown;
    open = true;
  }

  function save(event: SubmitEvent): void {
    event.preventDefault();
    onpick(picked);
    open = false;
  }
</script>

<button type="button" class="gear" title={t.dashDrivePick} aria-label={t.dashDrivePick} onclick={start} data-testid="drive-pick">
  <Icon name="gear" />
</button>

<Dialog id="dashboard-drive" title={t.dashDriveTitle} {open} onclose={() => (open = false)}>
  <form novalidate onsubmit={save}>
    <fieldset>
      <legend class="visually-hidden">{t.dashDriveTitle}</legend>
      {#each drives as d (d.mount_point)}
        <label>
          <input type="radio" name="dashboard-drive" value={d.mount_point} bind:group={picked} />
          <span class="name">{d.mount_point === '/' ? t.dashDriveSystem : mountText(d.mount_point)}</span>
          <span class="used num">{fmt('storageUsedOf', { used: formatBytes(d.used_bytes) ?? '', total: formatBytes(d.total_bytes) ?? '' })}</span>
        </label>
      {/each}
    </fieldset>
    <div class="buttons">
      <button type="button" onclick={() => (open = false)}>{t.updCancel}</button>
      <button type="submit" class="primary">{t.dashDriveSave}</button>
    </div>
  </form>
</Dialog>

<style>
  .gear {
    position: absolute;
    top: var(--space-3);
    right: var(--space-3);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-width: var(--target-min);
    min-height: var(--target-min);
    padding: 0;
    color: var(--color-text-secondary);
    background: transparent;
    border-color: transparent;
  }

  form {
    display: grid;
    gap: var(--space-4);
  }

  fieldset {
    display: grid;
    margin: 0;
    padding: 0;
    border: 0;
  }

  label {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0 var(--space-3);
    min-height: var(--target-min);
    padding-block: var(--space-1);
  }

  label + label {
    border-top: 1px solid var(--color-border);
  }

  .name {
    font-weight: var(--weight-semibold);
    overflow-wrap: anywhere;
  }

  .used {
    margin-inline-start: auto;
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: var(--space-2);
  }
</style>
